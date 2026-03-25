package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

var (
	errOmitBackgroundWithoutPrintBackground = errors.New("omitBackground requires printBackground to be enabled")
	errInvalidEvaluationExpression          = errors.New("invalid waitForExpression")
	errInvalidSelectorQuery                 = errors.New("invalid waitForSelector")
)

func urlToPDF(ctx context.Context, targetURL, outputPath string, opt pdfOptions) error {
	if opt.OmitBackground && !opt.PrintBackground {
		return errOmitBackgroundWithoutPrintBackground
	}

	tasks := chromedp.Tasks{
		network.Enable(),
		chromedp.Navigate(targetURL),
		waitAfterNavigate(opt),
		hideDefaultWhiteBackground(opt.OmitBackground, opt.PrintBackground),
		forceExactColors(opt.PrintBackground),
		emulateMedia(opt),
		waitForExpressionBeforePrint(opt.WaitForExpression),
		waitForSelectorBeforePrint(opt.WaitForSelector),
		waitDelayBeforePrint(opt.WaitDelay),
		printToPDFAction(outputPath, opt),
		page.Close(),
	}

	if err := chromedp.Run(ctx, tasks); err != nil {
		if errors.Is(err, errInvalidEvaluationExpression) || errors.Is(err, errInvalidSelectorQuery) {
			return err
		}
		return fmt.Errorf("chromedp: %w", err)
	}
	return nil
}

func waitAfterNavigate(opt pdfOptions) chromedp.ActionFunc {
	return func(ctx context.Context) error {
		if err := chromedp.WaitReady("body").Do(ctx); err != nil {
			return fmt.Errorf("wait body: %w", err)
		}
		if opt.SkipNetworkIdleEvent {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1500 * time.Millisecond):
			return nil
		}
	}
}

func hideDefaultWhiteBackground(omitBackground, printBackground bool) chromedp.ActionFunc {
	return func(ctx context.Context) error {
		if !omitBackground {
			return nil
		}
		if !printBackground {
			return errOmitBackgroundWithoutPrintBackground
		}
		return emulation.SetDefaultBackgroundColorOverride().WithColor(&cdp.RGBA{R: 0, G: 0, B: 0, A: 0}).Do(ctx)
	}
}

func forceExactColors(printBackground bool) chromedp.ActionFunc {
	return func(ctx context.Context) error {
		css := `html { -webkit-print-color-adjust: exact !important; }`
		if !printBackground {
			css = `html, body { background: none !important; }`
		}
		script := fmt.Sprintf(`(() => {
			const css = %q;
			const style = document.createElement('style');
			style.type = 'text/css';
			style.appendChild(document.createTextNode(css));
			document.head.appendChild(style);
		})();`, css)
		return chromedp.Evaluate(script, nil).Do(ctx)
	}
}

func emulateMedia(opt pdfOptions) chromedp.ActionFunc {
	return func(ctx context.Context) error {
		if opt.EmulatedMediaType == "" && len(opt.EmulatedMediaFeatures) == 0 {
			return nil
		}
		em := emulation.SetEmulatedMedia()
		if opt.EmulatedMediaType != "" {
			em = em.WithMedia(opt.EmulatedMediaType)
		}
		if len(opt.EmulatedMediaFeatures) > 0 {
			features := make([]*emulation.MediaFeature, 0, len(opt.EmulatedMediaFeatures))
			for k, v := range opt.EmulatedMediaFeatures {
				features = append(features, &emulation.MediaFeature{Name: k, Value: v})
			}
			em = em.WithFeatures(features)
		}
		return em.Do(ctx)
	}
}

func waitForExpressionBeforePrint(expression string) chromedp.ActionFunc {
	return func(ctx context.Context) error {
		if expression == "" {
			return nil
		}
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return fmt.Errorf("waitForExpression: %w", ctx.Err())
			case <-ticker.C:
				var ok bool
				if err := chromedp.Evaluate(expression, &ok).Do(ctx); err != nil {
					return fmt.Errorf("%w: %v", errInvalidEvaluationExpression, err)
				}
				if ok {
					return nil
				}
			}
		}
	}
}

func waitForSelectorBeforePrint(selector string) chromedp.ActionFunc {
	return func(ctx context.Context) error {
		if selector == "" {
			return nil
		}
		err := chromedp.WaitVisible(selector, chromedp.ByQuery, chromedp.RetryInterval(100*time.Millisecond)).Do(ctx)
		if err != nil {
			return fmt.Errorf("%w: %v", errInvalidSelectorQuery, err)
		}
		return nil
	}
}

func waitDelayBeforePrint(d time.Duration) chromedp.ActionFunc {
	return func(ctx context.Context) error {
		if d <= 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
			return nil
		}
	}
}

func printToPDFAction(outputPath string, options pdfOptions) chromedp.ActionFunc {
	return func(ctx context.Context) error {
		paperHeight := options.PaperHeight
		pageRanges := options.NativePageRanges
		if options.SinglePage {
			_, _, _, _, _, cssContentSize, err := page.GetLayoutMetrics().Do(ctx)
			if err != nil {
				return fmt.Errorf("layout metrics: %w", err)
			}
			paperHeight = cssContentSize.Height / 96
			pageRanges = "1"
		}

		printToPdf := page.PrintToPDF().
			WithTransferMode(page.PrintToPDFTransferModeReturnAsStream).
			WithLandscape(options.Landscape).
			WithPrintBackground(options.PrintBackground).
			WithScale(options.Scale).
			WithPaperWidth(options.PaperWidth).
			WithPaperHeight(paperHeight).
			WithMarginTop(options.MarginTop).
			WithMarginBottom(options.MarginBottom).
			WithMarginLeft(options.MarginLeft).
			WithMarginRight(options.MarginRight).
			WithPageRanges(pageRanges).
			WithPreferCSSPageSize(options.PreferCssPageSize).
			WithGenerateDocumentOutline(options.GenerateDocumentOutline).
			WithGenerateTaggedPDF(options.GenerateTaggedPdf)

		def := defaultPDFOptions()
		if options.HeaderHTML == def.HeaderHTML && options.FooterHTML == def.FooterHTML {
			printToPdf = printToPdf.WithDisplayHeaderFooter(false)
		} else {
			printToPdf = printToPdf.
				WithDisplayHeaderFooter(true).
				WithHeaderTemplate(options.HeaderHTML).
				WithFooterTemplate(options.FooterHTML)
		}

		_, stream, err := printToPdf.Do(ctx)
		if err != nil {
			return fmt.Errorf("print to PDF: %w", err)
		}

		reader := &streamReader{ctx: ctx, handle: stream}
		defer reader.Close()

		f, err := os.OpenFile(outputPath, os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()

		_, err = bufio.NewReader(reader).WriteTo(f)
		return err
	}
}
