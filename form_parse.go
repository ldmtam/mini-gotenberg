package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type chromiumOptions struct {
	SkipNetworkIdleEvent  bool
	WaitDelay             time.Duration
	WaitForExpression     string
	WaitForSelector       string
	UserAgent             string
	ExtraHTTPHeaders      map[string]string
	EmulatedMediaType     string
	EmulatedMediaFeatures map[string]string
	OmitBackground        bool
	CookiesJSON           string // raw; parsed at PDF time
}

type pdfOptions struct {
	chromiumOptions

	Landscape               bool
	PrintBackground         bool
	Scale                   float64
	SinglePage              bool
	PaperWidth              float64
	PaperHeight             float64
	MarginTop               float64
	MarginBottom            float64
	MarginLeft              float64
	MarginRight             float64
	NativePageRanges        string
	HeaderHTML              string
	FooterHTML              string
	PreferCssPageSize       bool
	GenerateDocumentOutline bool
	GenerateTaggedPdf       bool
}

func defaultPDFOptions() pdfOptions {
	return pdfOptions{
		chromiumOptions: chromiumOptions{
			SkipNetworkIdleEvent: true,
		},
		Scale:        1.0,
		PaperWidth:   8.5,
		PaperHeight:  11,
		MarginTop:    0.39,
		MarginBottom: 0.39,
		MarginLeft:   0.39,
		MarginRight:  0.39,
		HeaderHTML:   "<html><head></head><body></body></html>",
		FooterHTML:   "<html><head></head><body></body></html>",
	}
}

type formFiles map[string]string

func getValue(values map[string][]string, key string) (string, bool) {
	v, ok := values[key]
	if !ok || len(v) == 0 {
		return "", false
	}
	return v[0], true
}

func parseBool(values map[string][]string, key string, def bool) (bool, error) {
	s, ok := getValue(values, key)
	if !ok || s == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, fmt.Errorf("form field %q: %w", key, err)
	}
	return b, nil
}

func parseFloat(values map[string][]string, key string, def float64) (float64, error) {
	s, ok := getValue(values, key)
	if !ok || s == "" {
		return def, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("form field %q: %w", key, err)
	}
	return f, nil
}

func parseDuration(values map[string][]string, key string, def time.Duration) (time.Duration, error) {
	s, ok := getValue(values, key)
	if !ok || s == "" {
		return def, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("form field %q: %w", key, err)
	}
	return d, nil
}

func parseInches(values map[string][]string, key string, def float64) (float64, error) {
	s, ok := getValue(values, key)
	if !ok || s == "" {
		return def, nil
	}

	for _, unit := range []string{"pt", "px", "in", "mm", "cm", "pc"} {
		if !strings.HasSuffix(s, unit) {
			continue
		}

		val, err := strconv.ParseFloat(strings.TrimSuffix(s, unit), 64)
		if err != nil {
			return 0, fmt.Errorf("form field %q: %w", key, err)
		}

		switch unit {
		case "pt":
			return val * (1.0 / 72.0), nil
		case "px":
			return val * (1.0 / 96.0), nil
		case "in":
			return val, nil
		case "mm":
			return val * (1.0 / 25.4), nil
		case "cm":
			return val * (1.0 / 2.54), nil
		case "pc":
			return val * (1.0 / 6.0), nil
		}
	}

	val, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("form field %q: %w", key, err)
	}

	return val, nil
}

func pathForFile(files formFiles, filename string) (string, bool) {
	for name, p := range files {
		ext := filepath.Ext(name)
		nameLowerExt := strings.TrimSuffix(name, ext) + strings.ToLower(ext)
		if name == filename || nameLowerExt == filename {
			return p, true
		}
	}
	return "", false
}

func readOptionalFileContent(files formFiles, filename string, defaultContent string) (string, error) {
	p, ok := pathForFile(files, filename)
	if !ok {
		return defaultContent, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("read form file %q: %w", filename, err)
	}
	return string(b), nil
}

func parseChromiumPDFOptions(values map[string][]string, files formFiles) (pdfOptions, error) {
	o := defaultPDFOptions()
	var err error

	if o.chromiumOptions.SkipNetworkIdleEvent, err = parseBool(values, "skipNetworkIdleEvent", true); err != nil {
		return o, err
	}

	if o.WaitDelay, err = parseDuration(values, "waitDelay", 0); err != nil {
		return o, err
	}

	o.WaitForExpression, _ = getValue(values, "waitForExpression")
	o.WaitForSelector, _ = getValue(values, "waitForSelector")
	o.UserAgent, _ = getValue(values, "userAgent")

	if raw, ok := getValue(values, "extraHttpHeaders"); ok && raw != "" {
		if err := json.Unmarshal([]byte(raw), &o.ExtraHTTPHeaders); err != nil {
			return o, fmt.Errorf("extraHttpHeaders: %w", err)
		}
	}

	if emt, ok := getValue(values, "emulatedMediaType"); ok && emt != "" {
		if emt != "screen" && emt != "print" {
			return o, errors.New("emulatedMediaType must be screen, print, or empty")
		}
		o.EmulatedMediaType = emt
	}

	if raw, ok := getValue(values, "emulatedMediaFeatures"); ok && raw != "" {
		if err := json.Unmarshal([]byte(raw), &o.EmulatedMediaFeatures); err != nil {
			return o, fmt.Errorf("emulatedMediaFeatures: %w", err)
		}
	}

	if o.OmitBackground, err = parseBool(values, "omitBackground", false); err != nil {
		return o, err
	}

	o.CookiesJSON, _ = getValue(values, "cookies")

	if o.Landscape, err = parseBool(values, "landscape", false); err != nil {
		return o, err
	}

	if o.PrintBackground, err = parseBool(values, "printBackground", false); err != nil {
		return o, err
	}
	if o.Scale, err = parseFloat(values, "scale", 1.0); err != nil {
		return o, err
	}
	if o.Scale <= 0 {
		return o, errors.New("scale must be positive")
	}
	if o.SinglePage, err = parseBool(values, "singlePage", false); err != nil {
		return o, err
	}
	if o.PaperWidth, err = parseInches(values, "paperWidth", 8.5); err != nil {
		return o, err
	}
	if o.PaperHeight, err = parseInches(values, "paperHeight", 11); err != nil {
		return o, err
	}
	if o.MarginTop, err = parseInches(values, "marginTop", 0.39); err != nil {
		return o, err
	}
	if o.MarginBottom, err = parseInches(values, "marginBottom", 0.39); err != nil {
		return o, err
	}
	if o.MarginLeft, err = parseInches(values, "marginLeft", 0.39); err != nil {
		return o, err
	}
	if o.MarginRight, err = parseInches(values, "marginRight", 0.39); err != nil {
		return o, err
	}
	o.NativePageRanges, _ = getValue(values, "nativePageRanges")

	defH := o.HeaderHTML
	defF := o.FooterHTML
	if o.HeaderHTML, err = readOptionalFileContent(files, "header.html", defH); err != nil {
		return o, err
	}
	if o.FooterHTML, err = readOptionalFileContent(files, "footer.html", defF); err != nil {
		return o, err
	}
	if o.PreferCssPageSize, err = parseBool(values, "preferCssPageSize", false); err != nil {
		return o, err
	}
	if o.GenerateDocumentOutline, err = parseBool(values, "generateDocumentOutline", false); err != nil {
		return o, err
	}
	if o.GenerateTaggedPdf, err = parseBool(values, "generateTaggedPdf", false); err != nil {
		return o, err
	}

	if math.IsNaN(o.PaperWidth) || math.IsNaN(o.PaperHeight) {
		return o, errors.New("invalid paper dimensions")
	}

	return o, nil
}
