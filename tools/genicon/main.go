// genicon 用纯 Go 标准库生成应用图标（64x64 与 256x256 PNG）。
// 图形：深蓝渐变圆角方块 + 白色网络节点（上方一个、下方两个及连线），与网页 favicon 呼应。
// 通过 4x 超采样平均降采样获得平滑边缘，不依赖任何图片库或外部命令。
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// super 为超采样倍数（每个目标像素用 super*super 个子样本平均）。
const super = 4

func main() {
	out := flag.String("out", "fpk", "输出目录（fpk 根目录）")
	flag.Parse()
	targets := []struct {
		size int
		rel  string
	}{
		{64, "ICON.PNG"},
		{256, "ICON_256.PNG"},
		{64, "app/ui/images/icon_64.png"},
		{256, "app/ui/images/icon_256.png"},
	}
	for _, t := range targets {
		img := render(t.size)
		path := filepath.Join(*out, t.rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			fatal(err)
		}
		if err := writePNG(path, img); err != nil {
			fatal(err)
		}
		fmt.Printf("icon: %s (%dx%d)\n", path, t.size, t.size)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "genicon:", err)
	os.Exit(1)
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// render 生成 size x size 的图标（4x 超采样后按 4x4 平均降采样）。
func render(size int) *image.RGBA {
	hi := size * super
	acc := make([]float64, size*size*4)
	for y := 0; y < hi; y++ {
		for x := 0; x < hi; x++ {
			u := (float64(x) + 0.5) / float64(hi)
			v := (float64(y) + 0.5) / float64(hi)
			r, g, b, a := sample(u, v)
			if a <= 0 {
				continue
			}
			dx := x / super
			dy := y / super
			idx := (dy*size + dx) * 4
			acc[idx] += r * a
			acc[idx+1] += g * a
			acc[idx+2] += b * a
			acc[idx+3] += a
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	samples := float64(super * super)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			idx := (y*size + x) * 4
			aSum := acc[idx+3]
			if aSum <= 0 {
				continue
			}
			coverage := aSum / samples
			img.SetRGBA(x, y, color.RGBA{
				R: clamp8(acc[idx] / aSum),
				G: clamp8(acc[idx+1] / aSum),
				B: clamp8(acc[idx+2] / aSum),
				A: clamp8(coverage),
			})
		}
	}
	return img
}

// sample 返回归一化坐标 (u, v) 处的颜色（直通 alpha：颜色为覆盖内的平均色权，用于超采样累加）。
func sample(u, v float64) (r, g, b, a float64) {
	if !insideRoundedRect(u, v) {
		return 0, 0, 0, 0
	}
	// 白色图形：三个节点圆环 + 两条斜线与一条底线
	if onNetworkGlyph(u, v) {
		return 1, 1, 1, 1
	}
	// 背景：左上 #2563EB 到右下 #0F172A 的线性渐变
	t := (u + v) / 2
	// 归一化到 0..1 的渐变位置
	t0, t1 := 0.08, 0.96
	f := clamp01((t - t0) / (t1 - t0))
	// #2563EB = (37, 99, 235)，#0F172A = (15, 23, 42)
	rr := lerp(37, 15, f) / 255
	gg := lerp(99, 23, f) / 255
	bb := lerp(235, 42, f) / 255
	return rr, gg, bb, 1
}

func onNetworkGlyph(u, v float64) bool {
	// 圆环参数
	nodes := [][2]float64{{0.5, 0.25}, {0.26, 0.72}, {0.74, 0.72}}
	ringR := 0.088
	stroke := 0.042
	for _, n := range nodes {
		d := math.Hypot(u-n[0], v-n[1])
		if math.Abs(d-ringR) <= stroke/2 {
			return true
		}
	}
	// 连线：上→左下、上→右下、左下→右下
	lines := [][4]float64{
		{0.5, 0.25, 0.26, 0.72},
		{0.5, 0.25, 0.74, 0.72},
		{0.26, 0.72, 0.74, 0.72},
	}
	for _, l := range lines {
		if distToSegment(u, v, l[0], l[1], l[2], l[3]) <= stroke/2 {
			return true
		}
	}
	return false
}

func distToSegment(px, py, ax, ay, bx, by float64) float64 {
	dx := bx - ax
	dy := by - ay
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = ((px-ax)*dx + (py-ay)*dy) / l2
		t = clamp01(t)
	}
	projX := ax + t*dx
	projY := ay + t*dy
	return math.Hypot(px-projX, py-projY)
}

func insideRoundedRect(u, v float64) bool {
	const cx, cy = 0.5, 0.5
	const half = 0.46
	const radius = 0.22
	ax := math.Abs(u - cx)
	ay := math.Abs(v - cy)
	if ax > half || ay > half {
		return false
	}
	qx := math.Max(ax-(half-radius), 0)
	qy := math.Max(ay-(half-radius), 0)
	return qx*qx+qy*qy <= radius*radius
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clamp8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return uint8(math.Round(v * 255))
}
