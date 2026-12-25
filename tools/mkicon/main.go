// Command mkicon 生成应用的图标资源，全部由 internal/fishicon 的像素大肥鱼
// 推导，不依赖任何外部图片文件：
//
//	go run ./tools/mkicon                  生成 build/appicon.png、build/windows/icon.ico、timer-res_windows_*.syso
//	go run ./tools/mkicon -preview p.png   另外输出一张各尺寸预览（浅底 / 深底各一行）
//
// 为什么本地构建也要这一步：wails build 会拿 build/windows/icon.ico
// 编出 <name>-res.syso 再让 go build 链进 exe；而 ./build.sh 是裸 go build，
// 没有 syso 就没有图标、DPI 清单和版本信息。这里用 Wails CLI 同一个库（tc-hib/winres）
// 产出同样的东西，本地和 CI 打出来的 exe 一致。
//
// 画法：深色圆角底板（配色和主窗口卡片一致：surface 渐变 + 顶部一团主色光晕 +
// 1px 淡亮边），角色像素画最近邻整数倍放大后居中。整数倍是硬约束——像素画一旦
// 非整数缩放就参差，让系统缩更糊，所以 icon.ico 里 16 到 256 的常见尺寸全部给全。
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"timer/internal/fishicon"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

// icoSizes 是 icon.ico 里放的尺寸。20/24/40 是 100%/125% 缩放下任务栏、
// 标题栏和列表视图实际会要的尺寸，缺了就会被系统缩糊。
var icoSizes = []int{16, 20, 24, 32, 40, 48, 64, 128, 256}

// 底板配色，对应 style.css 的 --surface-1 / --surface-2 / --tone-idle。
var (
	tileTop    = color.NRGBA{R: 26, G: 34, B: 56, A: 255}
	tileBottom = color.NRGBA{R: 10, G: 15, B: 26, A: 255}
	tileGlow   = color.NRGBA{R: 125, G: 155, B: 200, A: 255}
)

const (
	tileRadius = 0.22 // 圆角半径，相对边长
	tileFill   = 0.78 // 角色高度占边长的目标比例（实际按整数倍放大就近取整）
	tileGlowA  = 0.16 // 顶部光晕不透明度
	tileRim    = 0.09 // 内侧亮边，同卡片的 border rgba(255,255,255,.09)
)

func main() {
	preview := flag.String("preview", "", "另外输出一张各尺寸预览图到这个路径")
	flag.Parse()

	if err := run(*preview); err != nil {
		fmt.Fprintln(os.Stderr, "生成图标失败:", err)
		os.Exit(1)
	}
}

func run(preview string) error {
	imgs := make([]image.Image, 0, len(icoSizes))
	for _, s := range icoSizes {
		imgs = append(imgs, render(s))
	}

	// 1) build/appicon.png：macOS 的 icns 从这里生成（wails build 自动做），1024 是惯例尺寸
	if err := writePNG(filepath.Join("build", "appicon.png"), render(1024)); err != nil {
		return err
	}

	// 2) build/windows/icon.ico：wails build 发现它已存在就直接用，不再从 appicon.png 重生成
	ico, err := winres.NewIconFromImages(imgs)
	if err != nil {
		return err
	}
	var icoBuf bytes.Buffer
	if err := ico.SaveICO(&icoBuf); err != nil {
		return err
	}
	icoPath := filepath.Join("build", "windows", "icon.ico")
	if err := os.WriteFile(icoPath, icoBuf.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Printf("已生成 %s（%d 字节，%d 个尺寸）\n", icoPath, icoBuf.Len(), len(icoSizes))

	// 3) *.syso：图标 + DPI 清单 + 版本信息，go build 会自动链接主包目录下的 *_windows_<arch>.syso
	if err := writeSysos(ico); err != nil {
		return err
	}

	if preview != "" {
		return writePNG(preview, contactSheet())
	}
	return nil
}

// ---------- 像素画渲染 ----------

// sprite 把 16×16 网格裁到角色的包围盒（去掉四周的空行空列），
// 返回每格的颜色，透明格为零值 NRGBA。
func sprite() [][]color.NRGBA {
	rows := fishicon.Pixels
	minX, maxX, minY, maxY := len(rows[0]), -1, len(rows), -1
	for y, row := range rows {
		for x := range row {
			if c := fishicon.Palette[row[x]]; c[3] > 0 {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	out := make([][]color.NRGBA, maxY-minY+1)
	for y := range out {
		out[y] = make([]color.NRGBA, maxX-minX+1)
		for x := range out[y] {
			c := fishicon.Palette[rows[y+minY][x+minX]]
			out[y][x] = color.NRGBA{R: c[0], G: c[1], B: c[2], A: c[3]}
		}
	}
	return out
}

// render 产出 size×size 的图标：圆角底板 + 居中的角色。
//
// 放大倍数 k 四舍五入取整数（最小 1）：各尺寸的角色占边长 58%~88%，
// 小尺寸看着满一点、大尺寸留白多一点，这是整数倍放大的必然折中。
func render(size int) *image.NRGBA {
	sp := sprite()
	h, w := len(sp), len(sp[0])
	k := math.Max(1, math.Round(float64(size)*tileFill/float64(h)))

	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	drawTile(img)
	x0 := (float64(size) - float64(w)*k) / 2
	y0 := (float64(size) - float64(h)*k) / 2
	for y := 0; y < size; y++ {
		sy := int(math.Floor((float64(y) - y0) / k))
		if sy < 0 || sy >= h {
			continue
		}
		for x := 0; x < size; x++ {
			sx := int(math.Floor((float64(x) - x0) / k))
			if sx < 0 || sx >= w {
				continue
			}
			if c := sp[sy][sx]; c.A > 0 {
				img.SetNRGBA(x, y, c)
			}
		}
	}
	return img
}

// drawTile 铺圆角底板：上下渐变 + 顶部一团光晕 + 内侧一圈极淡的亮边，边缘 1px 抗锯齿。
func drawTile(img *image.NRGBA) {
	size := img.Rect.Dx()
	r := tileRadius * float64(size)
	half := float64(size) / 2
	for y := 0; y < size; y++ {
		base := lerp(tileTop, tileBottom, float64(y)/float64(size-1))
		for x := 0; x < size; x++ {
			px, py := float64(x)+0.5-half, float64(y)+0.5-half
			d := roundedDistance(px, py, half, r)
			cov := math.Max(0, math.Min(1, 0.5-d))
			if cov <= 0 {
				continue
			}
			// 光晕：主窗口卡片顶部那团 radial-gradient 的近似——椭圆从顶心往下 62% 处淡出
			dx := px / (0.62 * float64(size) * 1.2)
			dy := (float64(y) + 0.5) / (0.62 * float64(size))
			c := base
			if g := 1 - math.Hypot(dx, dy); g > 0 {
				c = lerp(base, tileGlow, tileGlowA*g*g)
			}
			// 亮边：最外 1px 往里淡出，让深色壁纸上也看得出底板轮廓
			if rim := tileRim * math.Max(0, math.Min(1, 1+d)); rim > 0 {
				c = lerp(c, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, rim)
			}
			c.A = uint8(math.Round(255 * cov))
			img.SetNRGBA(x, y, c)
		}
	}
}

// roundedDistance 是点 (px, py)（相对中心）到半边长 half、圆角 r 的方形的带符号距离，
// 内负外正。
func roundedDistance(px, py, half, r float64) float64 {
	qx := math.Abs(px) - (half - r)
	qy := math.Abs(py) - (half - r)
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func lerp(a, b color.NRGBA, t float64) color.NRGBA {
	t = math.Max(0, math.Min(1, t))
	return color.NRGBA{
		R: uint8(math.Round(float64(a.R) + (float64(b.R)-float64(a.R))*t)),
		G: uint8(math.Round(float64(a.G) + (float64(b.G)-float64(a.G))*t)),
		B: uint8(math.Round(float64(a.B) + (float64(b.B)-float64(a.B))*t)),
		A: 255,
	}
}

// ---------- 预览图 ----------

// contactSheet 浅底、深底各一行，把各尺寸放大排开：≤64 放大 4 倍，128 放大 2 倍，
// 256 原尺寸，行高按 256 算。
func contactSheet() image.Image {
	const (
		pad  = 16
		rowH = 256 + pad*2
	)
	w := pad
	for _, s := range icoSizes {
		w += s*zoomFor(s) + pad
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, rowH*2))
	bg := [2]color.NRGBA{{235, 238, 245, 255}, {24, 26, 32, 255}}
	for row := 0; row < 2; row++ {
		ry := row * rowH
		for y := ry; y < ry+rowH; y++ {
			for x := 0; x < w; x++ {
				out.SetNRGBA(x, y, bg[row])
			}
		}
		x := pad
		for _, s := range icoSizes {
			big := zoomNRGBA(render(s), zoomFor(s))
			by := ry + (rowH-big.Rect.Dy())/2
			for y := 0; y < big.Rect.Dy(); y++ {
				for xx := 0; xx < big.Rect.Dx(); xx++ {
					if c := big.NRGBAAt(xx, y); c.A > 0 {
						out.SetNRGBA(x+xx, by+y, c)
					}
				}
			}
			x += big.Rect.Dx() + pad
		}
	}
	return out
}

func zoomFor(size int) int {
	switch {
	case size <= 64:
		return 4
	case size <= 128:
		return 2
	default:
		return 1
	}
}

func zoomNRGBA(src *image.NRGBA, f int) *image.NRGBA {
	w, h := src.Rect.Dx()*f, src.Rect.Dy()*f
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if c := src.NRGBAAt(x/f, y/f); c.A > 0 {
				dst.SetNRGBA(x, y, c)
			}
		}
	}
	return dst
}

// ---------- syso（图标 + 清单 + 版本信息） ----------

// writeSysos 用 Wails CLI 同样的方式编出资源目标文件：清单和版本信息来自
// build/windows/ 下的 wails.exe.manifest / info.json，里面的 {{.Info.X}} 占位符
// 按 wails.json 的 info 填。
func writeSysos(ico *winres.Icon) error {
	project, err := readProjectInfo()
	if err != nil {
		return err
	}

	manifestXML, err := os.ReadFile(filepath.Join("build", "windows", "wails.exe.manifest"))
	if err != nil {
		return err
	}
	manifest, err := winres.AppManifestFromXML(project.expand(manifestXML))
	if err != nil {
		return fmt.Errorf("解析 wails.exe.manifest: %w", err)
	}

	infoJSON, err := os.ReadFile(filepath.Join("build", "windows", "info.json"))
	if err != nil {
		return err
	}
	var vi version.Info
	if err := vi.UnmarshalJSON(project.expand(infoJSON)); err != nil {
		return fmt.Errorf("解析 info.json: %w", err)
	}

	for arch, name := range map[winres.Arch]string{
		winres.ArchAMD64: "timer-res_windows_amd64.syso",
		winres.ArchARM64: "timer-res_windows_arm64.syso",
	} {
		rs := winres.ResourceSet{}
		if err := rs.SetIcon(winres.ID(1), ico); err != nil {
			return err
		}
		rs.SetManifest(manifest)
		rs.SetVersionInfo(vi)
		var buf bytes.Buffer
		if err := rs.WriteObject(&buf, arch); err != nil {
			return err
		}
		if err := os.WriteFile(name, buf.Bytes(), 0o644); err != nil {
			return err
		}
		fmt.Printf("已生成 %s（%d 字节）\n", name, buf.Len())
	}
	return nil
}

// projectInfo 是 wails.json 里填占位符要用的那几个字段。
type projectInfo struct {
	Name string `json:"name"`
	Info struct {
		CompanyName    string `json:"companyName"`
		ProductName    string `json:"productName"`
		ProductVersion string `json:"productVersion"`
		Copyright      string `json:"copyright"`
		Comments       string `json:"comments"`
	} `json:"info"`
}

func readProjectInfo() (*projectInfo, error) {
	data, err := os.ReadFile("wails.json")
	if err != nil {
		return nil, err
	}
	var p projectInfo
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("解析 wails.json: %w", err)
	}
	return &p, nil
}

// expand 把 Wails 模板里的 {{.Name}} / {{.Info.X}} 占位符换成 wails.json 里的值。
func (p *projectInfo) expand(tmpl []byte) []byte {
	r := strings.NewReplacer(
		"{{.Name}}", p.Name,
		"{{.Info.CompanyName}}", p.Info.CompanyName,
		"{{.Info.ProductName}}", p.Info.ProductName,
		"{{.Info.ProductVersion}}", p.Info.ProductVersion,
		"{{.Info.Copyright}}", p.Info.Copyright,
		"{{.Info.Comments}}", p.Info.Comments,
	)
	return []byte(r.Replace(string(tmpl)))
}

func writePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return err
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Printf("已生成 %s（%dx%d）\n", path, img.Bounds().Dx(), img.Bounds().Dy())
	return nil
}
