package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
)

func main() {
	addr := getenv("LISTEN", ":3000")
	timeout, err := time.ParseDuration(getenv("REQUEST_TIMEOUT", "120s"))
	if err != nil {
		log.Fatal(err)
	}

	maxConc := 4
	if s := os.Getenv("MAX_CONCURRENCY"); s != "" {
		var n int
		if _, err := fmt.Sscanf(s, "%d", &n); err == nil && n > 0 {
			maxConc = n
		}
	}
	sem := make(chan struct{}, maxConc)

	br := newBrowserRunner()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})

	h := &handler{br: br, sem: sem, timeout: timeout}
	mux.HandleFunc("POST /forms/chromium/convert/html", h.convertHTML)

	log.Printf("listening on %s (Gotenberg-compatible chromium PDF routes; Chromium starts on first convert)", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

type browserRunner struct {
	once       sync.Once
	browserCtx context.Context
	initErr    error
}

func newBrowserRunner() *browserRunner {
	return &browserRunner{}
}

func (b *browserRunner) context() (context.Context, error) {
	b.once.Do(func() {
		var (
			allocCtx    context.Context
			stopAlloc   context.CancelFunc
			browserCtx  context.Context
			stopBrowser context.CancelFunc
		)

		if u := strings.TrimSpace(os.Getenv("CHROME_DEVTOOLS_URL")); u != "" {
			// Remote headless Chrome (e.g. Docker chromedp/headless-shell, browserless, etc.).
			// chromedp resolves ws:// from http://host:port/ via /json/version when needed.
			log.Printf("connecting to remote Chromium at %s", u)
			allocCtx, stopAlloc = chromedp.NewRemoteAllocator(context.Background(), u)
			browserCtx, stopBrowser = chromedp.NewContext(allocCtx)
			b.browserCtx = browserCtx
			if err := chromedp.Run(browserCtx, chromedp.Navigate("about:blank")); err != nil {
				b.initErr = err
				stopBrowser()
				stopAlloc()
				return
			}
			log.Printf("remote Chromium ready (note: file:// HTML conversion needs shared filesystem or HTTP-served assets)")
			return
		}

		opts := append(chromedp.DefaultExecAllocatorOptions[:],
			chromedp.NoFirstRun,
			chromedp.NoDefaultBrowserCheck,
			chromedp.DisableGPU,
			chromedp.Flag("allow-file-access-from-files", true),
		)
		if p := os.Getenv("CHROME_BIN"); p != "" {
			opts = append(opts, chromedp.ExecPath(p))
		}

		allocCtx, stopAlloc = chromedp.NewExecAllocator(context.Background(), opts...)
		browserCtx, stopBrowser = chromedp.NewContext(allocCtx)
		b.browserCtx = browserCtx
		log.Printf("starting local Chromium...")
		if err := chromedp.Run(browserCtx, chromedp.Navigate("about:blank")); err != nil {
			b.initErr = err
			stopBrowser()
			stopAlloc()
			return
		}
		log.Printf("local Chromium ready")
	})
	if b.initErr != nil {
		return nil, b.initErr
	}
	return b.browserCtx, nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

type handler struct {
	br      *browserRunner
	sem     chan struct{}
	timeout time.Duration
}

func (h *handler) convertHTML(w http.ResponseWriter, r *http.Request) {
	h.withChrome(w, r, func(ctx context.Context, values map[string][]string, files formFiles, workDir string) error {
		indexPath, ok := pathForFile(files, "index.html")
		if !ok {
			return errBadRequest("form file 'index.html' is required")
		}

		opt, err := parseChromiumPDFOptions(values, files)
		if err != nil {
			return errBadRequest(err.Error())
		}

		target := "file://" + indexPath
		out := filepath.Join(workDir, randomName()+".pdf")
		if err := urlToPDF(ctx, target, out, opt); err != nil {
			return mapPDFError(err)
		}

		return writePDFAttachment(w, out)
	})
}

func (h *handler) withChrome(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, values map[string][]string, files formFiles, workDir string) error) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		http.Error(w, "Invalid 'Content-Type' header value: want 'multipart/form-data'", http.StatusUnsupportedMediaType)
		return
	}

	h.sem <- struct{}{}
	defer func() { <-h.sem }()

	if err := r.ParseMultipartForm(64 << 20); err != nil {
		http.Error(w, "Malformed multipart body", http.StatusBadRequest)
		return
	}
	defer func() {
		_ = r.MultipartForm.RemoveAll()
	}()

	workDir, err := os.MkdirTemp("", "gotenberg-chrome-pdf-*")
	if err != nil {
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}
	defer os.RemoveAll(workDir)

	files, err := persistMultipartFiles(r, workDir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	values := r.MultipartForm.Value
	bctx, err := h.br.context()
	if err != nil {
		log.Printf("chromium: %v", err)
		http.Error(w, "Chromium unavailable", http.StatusServiceUnavailable)
		return
	}

	tabCtx, tabCancel := chromedp.NewContext(bctx)
	defer tabCancel()
	pdfCtx, pdfCancel := context.WithTimeout(tabCtx, h.timeout)
	defer pdfCancel()

	if err := fn(pdfCtx, values, files, workDir); err != nil {
		var be *badRequestError
		if errors.As(err, &be) {
			http.Error(w, be.msg, http.StatusBadRequest)
			return
		}
		log.Printf("convert error: %v", err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
	}
}

func persistMultipartFiles(r *http.Request, workDir string) (formFiles, error) {
	files := make(formFiles)
	if r.MultipartForm == nil {
		return files, nil
	}
	for _, fhs := range r.MultipartForm.File {
		for _, fh := range fhs {
			name := filepath.Base(fh.Filename)
			if name == "." || name == "" {
				continue
			}
			dst := filepath.Join(workDir, name)
			if err := saveFormFile(fh, dst); err != nil {
				return nil, err
			}
			files[name] = dst
		}
	}
	return files, nil
}

func saveFormFile(fh *multipart.FileHeader, dst string) error {
	src, err := fh.Open()
	if err != nil {
		return err
	}
	defer src.Close()

	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = io.Copy(f, src)
	return err
}

func writePDFAttachment(w http.ResponseWriter, pdfPath string) error {
	b, err := os.ReadFile(pdfPath)
	if err != nil {
		return err
	}
	name := filepath.Base(pdfPath)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(b)))
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(b)
	return err
}

func randomName() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

type badRequestError struct{ msg string }

func (e *badRequestError) Error() string { return e.msg }

func errBadRequest(msg string) error {
	return &badRequestError{msg: msg}
}

func mapPDFError(err error) error {
	if errors.Is(err, errOmitBackgroundWithoutPrintBackground) {
		return errBadRequest("omitBackground requires printBackground set to true")
	}
	if errors.Is(err, errInvalidEvaluationExpression) {
		return errBadRequest("waitForExpression evaluation failed")
	}
	if errors.Is(err, errInvalidSelectorQuery) {
		return errBadRequest("waitForSelector failed")
	}
	return err
}
