package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestFitImageShrinksFlatLogo(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2400, 1200))
	for y := 0; y < 1200; y++ {
		for x := 0; x < 2400; x++ {
			switch {
			case (x/60+y/60)%2 == 0:
				src.SetNRGBA(x, y, color.NRGBA{1, 30, 108, 255})
			case x < 1200:
				src.SetNRGBA(x, y, color.NRGBA{250, 250, 250, uint8(245 + (x*7+y*13)%11)}) // JPEG-like noise
			}
		}
	}
	var in bytes.Buffer
	if err := png.Encode(&in, src); err != nil {
		t.Fatal(err)
	}
	out, ext, ok := fitImage(in.Bytes(), "png", brandMaxSide("sidebar"))
	if !ok || ext != "png" {
		t.Fatalf("not refitted: %v %s", ok, ext)
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 800 || b.Dy() != 400 {
		t.Fatalf("size %v", b)
	}
	if _, paletted := img.(*image.Paletted); !paletted {
		t.Fatal("flat logo should become a palette PNG")
	}
	if _, _, _, a := img.At(770, 399).RGBA(); a != 0 { // source block (38, 19): transparent
		t.Fatal("transparent corner lost its transparency")
	}
	if _, _, _, a := img.At(10, 10).RGBA(); a != 0xffff {
		t.Fatalf("opaque navy became translucent: %x", a)
	}
	if small, _, ok := fitImage(out, "png", 800); ok {
		t.Fatalf("already small image refitted again (%d bytes)", len(small))
	}
}

func TestParseCCCDQR(t *testing.T) {
	k, ok := parseCCCDQR("001099012345|123456789|Nguyễn Văn An|15081999|Nam|Số 12 Lê Lợi, Phường Hoàn Kiếm, Thành phố Hà Nội|20042021")
	if !ok || k.IDNumber != "001099012345" || k.FullName != "Nguyễn Văn An" || k.DateOfBirth != "1999-08-15" || k.IssueDate != "2021-04-20" || k.Gender != "Nam" || !k.FromQR {
		t.Fatalf("parsed %+v %v", k, ok)
	}
	for _, bad := range []string{"", "abc", "12345|x|y|15081999|Nam|a|20042021", "001099012345||Tên|99999999|Nam|a|20042021"} {
		if _, ok := parseCCCDQR(bad); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
	if cccdIssuer("2024-08-01") != "Bộ Công an" || cccdIssuer("2021-04-20") == "Bộ Công an" {
		t.Fatal("issuer by date")
	}
}

func TestConvertAddress(t *testing.T) {
	for _, c := range []struct{ in, ward, province string }{
		{"Số 12 Lê Lợi, Phường Hàng Bạc, Quận Hoàn Kiếm, Thành phố Hà Nội", "Phường Hoàn Kiếm", "Thành phố Hà Nội"},
		{"Ấp 3, Xã Tân Thạnh, Huyện Thới Lai, Thành phố Cần Thơ", "", "Thành phố Cần Thơ"},
		{"12 Lê Lợi, Phường Hoàn Kiếm, Thành phố Hà Nội", "Phường Hoàn Kiếm", "Thành phố Hà Nội"},
		{"Tổ 5, P. 05, Q. 3, TP. Hồ Chí Minh", "", "Thành phố Hồ Chí Minh"},
	} {
		out, ok := convertAddress(c.in)
		if !ok || out.Province != c.province || (c.ward != "" && out.Ward != c.ward) || out.WardCode == 0 {
			t.Errorf("%q → %+v %v", c.in, out, ok)
		}
	}
}
