// Package captcha 生成并校验登录图形验证码。
//
// 验证码状态存放在 Redis（经由 cache.Store），而不是进程内存：多实例部署时
// 任一实例签发的验证码在其它实例都能校验通过，不会出现「A 实例签发、B 实例
// 校验失败」导致登录随机失败。设计参考 go-vue-admin-api 的验证码（4 位数字、
// 5 分钟 TTL、同一验证码答错 5 次即作废），但把存储从进程内 map 换成了 Redis，
// 并把「校验通过 → 作废」做成原子操作。
//
// 校验语义：
//   - 有效期 5 分钟；
//   - 一次有效：校验通过后立即作废，重放同一组 (id, code) 会被拒绝；
//   - 同一验证码最多答错 5 次，达到即作废，防止在线穷举；
//   - 任何异常（不存在、过期、Redis 故障）一律判定失败（fail-closed）。
package captcha

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/big"
	"time"

	"github.com/lrm-rx/plinth/internal/pkg/cache"
)

const (
	// TTL 是验证码有效期。
	TTL = 5 * time.Minute
	// Length 是验证码位数。
	Length = 4
	// MaxFailures 是同一验证码允许答错的次数，达到后该验证码立即作废。
	MaxFailures = 5

	imageWidth  = 120
	imageHeight = 40
)

// Entry 是一次生成的验证码结果：ID 与 Image 返回给客户端，Code 只留在服务端
// 用于比对，绝不能随接口响应下发。
type Entry struct {
	ID    string
	Code  string
	Image string // data:image/png;base64,... 可直接作为 <img src>
}

var (
	fontColors = []color.RGBA{
		{0x22, 0x22, 0x22, 0xff},
		{0xcc, 0x33, 0x33, 0xff},
		{0x33, 0x66, 0xcc, 0xff},
		{0x33, 0x99, 0x33, 0xff},
	}
	noiseColors = []color.RGBA{{0xaa, 0xaa, 0xaa, 0xff}, {0xcc, 0xcc, 0xcc, 0xff}}
)

// Generate 生成一个新的验证码并写入 Redis，返回 id、明文与图片 data URL。
func Generate() (*Entry, error) {
	store := cache.GetStore()
	if store == nil {
		return nil, errors.New("captcha store is not initialized")
	}

	code, err := randomDigits(Length)
	if err != nil {
		return nil, err
	}
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return nil, fmt.Errorf("generate captcha id: %w", err)
	}
	id := hex.EncodeToString(idBytes)

	img, err := render(code)
	if err != nil {
		return nil, fmt.Errorf("render captcha image: %w", err)
	}
	if err := store.Set(codeKey(id), code, TTL); err != nil {
		return nil, fmt.Errorf("store captcha: %w", err)
	}
	return &Entry{ID: id, Code: code, Image: img}, nil
}

// Verify 校验答案。通过时原子消费掉该验证码（DelIfEquals），因此同一验证码
// 在被并发重放时只有一个请求能成功；答案错误则累计失败次数，达到上限作废。
// Redis 访问失败按校验失败处理（fail-closed）。
func Verify(id, answer string) bool {
	if id == "" || answer == "" {
		return false
	}
	store := cache.GetStore()
	if store == nil {
		return false
	}

	key := codeKey(id)
	want, err := store.Get(key)
	if err != nil || want == "" {
		// 不存在、已过期、已使用或 Redis 故障：一律拒绝。
		return false
	}

	if subtle.ConstantTimeCompare([]byte(want), []byte(answer)) != 1 {
		// 答错：累计该验证码的失败次数；首次计数时补上过期时间（与验证码同寿命）。
		if n, err := store.Incr(failKey(id)); err == nil {
			if n == 1 {
				_ = store.Expire(failKey(id), TTL)
			}
			if n >= MaxFailures {
				_ = store.Del(key)
				_ = store.Del(failKey(id))
			}
		}
		return false
	}

	// 只有真正完成「比对通过 → 原子删除」的请求算成功；并发重放会因
	// DelIfEquals 返回 false 而被拒。
	ok, err := store.DelIfEquals(key, want)
	if err != nil || !ok {
		return false
	}
	_ = store.Del(failKey(id))
	return true
}

func codeKey(id string) string { return "captcha:code:" + id }
func failKey(id string) string { return "captcha:fail:" + id }

func randomDigits(n int) (string, error) {
	out := make([]byte, n)
	for i := range out {
		v, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", fmt.Errorf("generate captcha digits: %w", err)
		}
		out[i] = byte('0' + v.Int64())
	}
	return string(out), nil
}

// render 把验证码画成 PNG 并编码成 data URL：浅色底 + 干扰线/噪点 + 3x5 点阵数字。
func render(code string) (string, error) {
	img := image.NewRGBA(image.Rect(0, 0, imageWidth, imageHeight))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{245, 245, 248, 0xff}}, image.Point{}, draw.Src)

	for i := 0; i < 6; i++ {
		noiseLine(img)
	}
	for i := 0; i < 60; i++ {
		noiseDot(img)
	}

	cell := imageWidth / len(code)
	for i := 0; i < len(code); i++ {
		scale := 3 + randInt(2) // 每个数字的像素块大小 3~4 像素
		x := i*cell + cell/4 + randInt(5)
		y := imageHeight/2 - (5*scale)/2 + randInt(4) - 2
		drawDigit(img, int(code[i]-'0'), x, y, scale, fontColors[randInt(len(fontColors))])
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func drawDigit(img *image.RGBA, digit, x, y, scale int, c color.RGBA) {
	if digit < 0 || digit > 9 {
		return
	}
	for row := 0; row < 5; row++ {
		for col := 0; col < 3; col++ {
			if digitBitmap[digit][row][col] == 1 {
				fillRect(img, x+col*scale, y+row*scale, scale, scale, c)
			}
		}
	}
}

func fillRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			img.SetRGBA(x+dx, y+dy, c) // SetRGBA 自带边界检查，越界部分自动忽略
		}
	}
}

func noiseLine(img *image.RGBA) {
	c := noiseColors[randInt(len(noiseColors))]
	x1, y1 := randInt(imageWidth), randInt(imageHeight)
	x2, y2 := randInt(imageWidth), randInt(imageHeight)
	const steps = 30
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := int(float64(x1) + t*float64(x2-x1))
		y := int(float64(y1) + t*float64(y2-y1))
		img.SetRGBA(x, y, c)
	}
}

func noiseDot(img *image.RGBA) {
	img.SetRGBA(randInt(imageWidth), randInt(imageHeight), noiseColors[randInt(len(noiseColors))])
}

// randInt 返回 [0, n) 内的均匀随机整数（crypto/rand）。
func randInt(n int) int {
	if n <= 0 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

// digitBitmap 是 0-9 的 3x5 点阵字模。
var digitBitmap = [10][5][3]byte{
	{{1, 1, 1}, {1, 0, 1}, {1, 0, 1}, {1, 0, 1}, {1, 1, 1}}, // 0
	{{0, 1, 0}, {1, 1, 0}, {0, 1, 0}, {0, 1, 0}, {1, 1, 1}}, // 1
	{{1, 1, 1}, {0, 0, 1}, {1, 1, 1}, {1, 0, 0}, {1, 1, 1}}, // 2
	{{1, 1, 1}, {0, 0, 1}, {1, 1, 1}, {0, 0, 1}, {1, 1, 1}}, // 3
	{{1, 0, 1}, {1, 0, 1}, {1, 1, 1}, {0, 0, 1}, {0, 0, 1}}, // 4
	{{1, 1, 1}, {1, 0, 0}, {1, 1, 1}, {0, 0, 1}, {1, 1, 1}}, // 5
	{{1, 1, 1}, {1, 0, 0}, {1, 1, 1}, {1, 0, 1}, {1, 1, 1}}, // 6
	{{1, 1, 1}, {0, 0, 1}, {0, 0, 1}, {0, 0, 1}, {0, 0, 1}}, // 7
	{{1, 1, 1}, {1, 0, 1}, {1, 1, 1}, {1, 0, 1}, {1, 1, 1}}, // 8
	{{1, 1, 1}, {1, 0, 1}, {1, 1, 1}, {0, 0, 1}, {1, 1, 1}}, // 9
}
