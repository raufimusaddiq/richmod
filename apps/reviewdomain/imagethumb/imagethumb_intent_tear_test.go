package imagethumb

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type thumbOp struct {
	Op      string `json:"op"`
	Width   int64  `json:"width"`
	Height  int64  `json:"height"`
	Garbage int64  `json:"garbage"`
}

func init() {
	RegisterTear(tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "imagethumb-intent", Description: "thumbnail is valid JPEG within 200px preserving aspect; garbage rejected", MaxSteps: 8, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			sizes := tearhost.GOneOf(
				tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("img")}, tearhost.GenField{Name: "width", Gen: tearhost.GElement(int64(1), int64(2), int64(3))}, tearhost.GenField{Name: "height", Gen: tearhost.GElement(int64(1), int64(2), int64(3))}),
				tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("img")}, tearhost.GenField{Name: "width", Gen: tearhost.GInt(1, 600)}, tearhost.GenField{Name: "height", Gen: tearhost.GInt(1, 600)}),
			)
			return []tearhost.Choice{
				tearhost.Generated("img", sizes, 4),
				tearhost.Generated("garbage", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("garbage")}, tearhost.GenField{Name: "garbage", Gen: tearhost.GInt(0, 3)}), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o thumbOp
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			if o.Op == "garbage" {
				_, err := JPEG([]byte("not an image"))
				out, _ := json.Marshal(map[string]any{"err": err != nil})
				w.Send("app", raw)
				return out, nil
			}
			src := image.NewRGBA(image.Rect(0, 0, int(o.Width), int(o.Height)))
			for y := 0; y < int(o.Height); y++ {
				for x := 0; x < int(o.Width); x++ {
					src.Set(x, y, color.RGBA{R: uint8((x*7 + y) % 251), G: uint8((y * 5) % 251), B: uint8((x * y) % 251), A: 255})
				}
			}
			var original bytes.Buffer
			if err := png.Encode(&original, src); err != nil {
				return nil, err
			}
			thumb, err := JPEG(original.Bytes())
			if err != nil {
				out, _ := json.Marshal(map[string]any{"err": true, "width": o.Width, "height": o.Height})
				w.Send("app", raw)
				return out, nil
			}
			cfg, _, derr := image.DecodeConfig(bytes.NewReader(thumb))
			out, _ := json.Marshal(map[string]any{"err": derr != nil, "tw": cfg.Width, "th": cfg.Height, "width": o.Width, "height": o.Height, "smaller": len(thumb) < original.Len(), "origLen": original.Len()})
			w.Send("app", raw)
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var o thumbOp
			_ = json.Unmarshal(sent.Action, &o)
			var got struct {
				Err     bool  `json:"err"`
				TW      int   `json:"tw"`
				TH      int   `json:"th"`
				Width   int64 `json:"width"`
				Height  int64 `json:"height"`
				Smaller bool  `json:"smaller"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			if o.Op == "garbage" {
				if !got.Err {
					return tearhost.Assert("thumb-rejects-garbage", "garbage accepted")
				}
				return nil
			}
			if got.Err {
				return tearhost.Assert("thumb-accepts-valid-image", "valid image rejected")
			}
			if got.TW < 1 || got.TH < 1 || got.TW > MaxEdge || got.TH > MaxEdge {
				return tearhost.Assert("thumb-within-max-edge", "size out of bounds")
			}
			if got.Width <= MaxEdge && got.Height <= MaxEdge && (got.TW != int(got.Width) || got.TH != int(got.Height)) {
				return tearhost.Assert("thumb-never-upscales", "small image changed size")
			}
			dw, dh := float64(got.TW), float64(got.TH)
			sw, sh := float64(got.Width), float64(got.Height)
			if dw*sh > 0 && dh*sw > 0 && got.Width > 4 && got.Height > 4 {
				ratio := dw * sh / (dh * sw)
				if ratio < 0.85 || ratio > 1.15 {
					return tearhost.Assert("thumb-preserves-aspect", "aspect drift")
				}
			}
			return nil
		},
	})
}
