package properties

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"
)

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func detectImageType(buf []byte) (string, string, error) {
	if len(buf) < 12 {
		return "", "", errors.New("file too short")
	}

	// WebP check: starts with RIFF and has WEBP at offset 8
	if string(buf[0:4]) == "RIFF" && string(buf[8:12]) == "WEBP" {
		return "image/webp", ".webp", nil
	}

	ct := http.DetectContentType(buf)
	switch {
	case strings.HasPrefix(ct, "image/jpeg"):
		return "image/jpeg", ".jpg", nil
	case strings.HasPrefix(ct, "image/png"):
		return "image/png", ".png", nil
	default:
		return "", "", errors.New("only jpg, png, or webp images are supported")
	}
}

// StripEXIF strips EXIF / GPS metadata from JPEG, PNG, or WebP byte streams
func StripEXIF(buf []byte, mimeType string) ([]byte, error) {
	switch mimeType {
	case "image/jpeg":
		img, err := jpeg.Decode(bytes.NewReader(buf))
		if err != nil {
			return stripJpegApp1(buf), nil
		}
		var out bytes.Buffer
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 88}); err != nil {
			return stripJpegApp1(buf), nil
		}
		return out.Bytes(), nil

	case "image/png":
		img, err := png.Decode(bytes.NewReader(buf))
		if err != nil {
			return buf, nil
		}
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			return buf, nil
		}
		return out.Bytes(), nil

	case "image/webp":
		return stripWebpExif(buf), nil

	default:
		return buf, nil
	}
}

func stripJpegApp1(data []byte) []byte {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return data
	}
	var out bytes.Buffer
	out.Write(data[0:2]) // SOI

	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			break
		}
		marker := data[i+1]
		if marker == 0xDA { // SOS - Start of Scan
			out.Write(data[i:])
			return out.Bytes()
		}
		length := int(data[i+2])<<8 | int(data[i+3])
		if i+2+length > len(data) {
			break
		}
		// Skip APP1 marker (0xFF, 0xE1) which carries EXIF GPS
		if marker != 0xE1 {
			out.Write(data[i : i+2+length])
		}
		i += 2 + length
	}
	return data
}

func stripWebpExif(data []byte) []byte {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return data
	}
	var out bytes.Buffer
	out.Write(data[0:12])

	i := 12
	for i+8 <= len(data) {
		chunkTag := string(data[i : i+4])
		chunkSize := int(uint32(data[i+4]) | uint32(data[i+5])<<8 | uint32(data[i+6])<<16 | uint32(data[i+7])<<24)
		paddedSize := (chunkSize + 1) &^ 1
		if i+8+paddedSize > len(data) {
			out.Write(data[i:])
			break
		}
		if chunkTag != "EXIF" {
			out.Write(data[i : i+8+paddedSize])
		}
		i += 8 + paddedSize
	}

	res := out.Bytes()
	if len(res) >= 8 {
		newSize := uint32(len(res) - 8)
		res[4] = byte(newSize)
		res[5] = byte(newSize >> 8)
		res[6] = byte(newSize >> 16)
		res[7] = byte(newSize >> 24)
	}
	return res
}
