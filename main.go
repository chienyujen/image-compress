package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
)

const (
	maxUploadSize = 32 << 20 // 32MB
	defaultAddr   = ":8080"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/compress", handleCompress)

	addr := getenv("ADDR", defaultAddr)
	s := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadTimeout:       15 * time.Second,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	fmt.Printf("image-compress server listening on %s\n", addr)
	if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		panic(err)
	}
}

// handleCompress handles multipart upload, optional resize, and re-encode.
func handleCompress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)
	if err := r.ParseMultipartForm(maxUploadSize); err != nil {
		http.Error(w, "invalid form: "+err.Error(), http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "file required: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()

	maxW := parseInt(r.FormValue("maxWidth"), 0)
	maxH := parseInt(r.FormValue("maxHeight"), 0)
	quality := parseInt(r.FormValue("quality"), 80)
	if quality < 1 || quality > 100 {
		quality = 80
	}
	outFormat := strings.ToLower(strings.TrimSpace(r.FormValue("format"))) // jpeg|png|gif; default jpeg
	if outFormat == "" {
		outFormat = "jpeg"
	}

	// Decode image
	srcData, err := readAllLimited(file, maxUploadSize)
	if err != nil {
		http.Error(w, "read file error: "+err.Error(), http.StatusBadRequest)
		return
	}
	srcImg, format, err := image.Decode(bytes.NewReader(srcData))
	if err != nil {
		http.Error(w, "decode image error: "+err.Error(), http.StatusBadRequest)
		return
	}

	// Compute target size
	srcBounds := srcImg.Bounds()
	sw := srcBounds.Dx()
	sh := srcBounds.Dy()
	tw, th := sw, sh
	if maxW > 0 || maxH > 0 {
		tw, th = fitWithin(sw, sh, maxW, maxH)
	}

	// Resize only if needed
	var dst image.Image
	if tw != sw || th != sh {
		dst = resizeCatmullRom(srcImg, tw, th)
	} else {
		// Ensure we have an RGBA for consistent encoding paths
		rgba := image.NewRGBA(srcBounds)
		draw.Draw(rgba, rgba.Bounds(), srcImg, srcBounds.Min, draw.Src)
		dst = rgba
	}

	// Content-Disposition for download hint (set before writing body)
	if header != nil {
		w.Header().Set("Content-Disposition", "inline; filename=compressed_"+sanitizeFilename(header.Filename))
	}

	// Encode output
	switch outFormat {
	case "jpg", "jpeg":
		w.Header().Set("Content-Type", "image/jpeg")
		if err := jpeg.Encode(w, dst, &jpeg.Options{Quality: quality}); err != nil {
			http.Error(w, "encode jpeg error: "+err.Error(), http.StatusInternalServerError)
			return
		}
	case "png":
		w.Header().Set("Content-Type", "image/png")
		if err := png.Encode(w, dst); err != nil {
			http.Error(w, "encode png error: "+err.Error(), http.StatusInternalServerError)
			return
		}
	case "gif":
		w.Header().Set("Content-Type", "image/gif")
		if err := gif.Encode(w, dst, nil); err != nil {
			http.Error(w, "encode gif error: "+err.Error(), http.StatusInternalServerError)
			return
		}
	default:
		http.Error(w, "unsupported output format", http.StatusBadRequest)
		return
	}

	_ = format // keep for potential logging; currently unused
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func parseInt(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

func readAllLimited(f multipart.File, max int64) ([]byte, error) {
	// Read into a byte slice progressively with a size limit.
	const chunk = 1 << 20 // 1MB
	var total int64
	b := make([]byte, chunk)
	out := make([]byte, 0, 4*chunk)
	for {
		n, err := f.Read(b)
		if n > 0 {
			total += int64(n)
			if total > max {
				return nil, fmt.Errorf("file too large; limit %d bytes", max)
			}
			out = append(out, b[:n]...)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	// We used strings.Builder path initially; keep only []byte
	return out, nil
}

// fitWithin computes target size preserving aspect ratio.
func fitWithin(sw, sh, maxW, maxH int) (int, int) {
	if maxW <= 0 && maxH <= 0 {
		return sw, sh
	}
	// If one bound missing, use the other to scale
	if maxW <= 0 {
		if sh <= maxH {
			return sw, sh
		}
		scale := float64(maxH) / float64(sh)
		return int(float64(sw)*scale + 0.5), maxH
	}
	if maxH <= 0 {
		if sw <= maxW {
			return sw, sh
		}
		scale := float64(maxW) / float64(sw)
		return maxW, int(float64(sh)*scale + 0.5)
	}
	// Both max provided; fit to the tighter constraint
	rw := float64(maxW) / float64(sw)
	rh := float64(maxH) / float64(sh)
	scale := rw
	if rh < rw {
		scale = rh
	}
	if scale >= 1.0 {
		return sw, sh
	}
	return int(float64(sw)*scale + 0.5), int(float64(sh)*scale + 0.5)
}

// resizeNearest performs nearest-neighbor scaling using only stdlib image.
func resizeCatmullRom(src image.Image, tw, th int) *image.RGBA {
	if tw <= 0 || th <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	return dst
}

// sanitizeFilename strips problematic characters for header usage.
func sanitizeFilename(name string) string {
	// very simple sanitizer: remove CR/LF and quotes
	name = strings.ReplaceAll(name, "\r", "_")
	name = strings.ReplaceAll(name, "\n", "_")
	name = strings.ReplaceAll(name, "\"", "_")
	if name == "" {
		return "image"
	}
	return name
}
