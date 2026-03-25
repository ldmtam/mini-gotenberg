# mini-gotenberg

A lightweight, Gotenberg-compatible HTTP service for converting HTML to PDF using Chromium/Chrome. Built with Go and the chromedp library, this service provides a simple REST API for high-quality PDF generation with extensive customization options.

## Features

- **Gotenberg-compatible API** - Drop-in replacement for Gotenberg's chromium conversion routes
- **HTML to PDF conversion** - Convert HTML files to high-quality PDFs using Chromium
- **Extensive PDF customization** - Control page size, margins, orientation, headers/footers, and more
- **Flexible Chrome deployment** - Supports both local and remote Chrome instances
- **Concurrent processing** - Configurable concurrency limits for efficient resource usage
- **Robust error handling** - Clear error messages for invalid configurations
- **Health check endpoint** - Simple health monitoring
- **Multi-architecture support** - Docker images for amd64, arm64, and other platforms

## Quick Start

### Docker (Recommended)

Build the Docker image:

```bash
docker build -t mini-gotenberg .
```

Run the container:

```bash
docker run -p 3000:3000 mini-gotenberg
```

### Local Development

Build the Go binary:

```bash
go build -o mini-gotenberg .
```

Run with local Chrome:

```bash
# Using system Chrome
CHROME_BIN=/usr/bin/google-chrome ./mini-gotenberg

# Or let chromedp find Chrome automatically
./mini-gotenberg
```

Run with remote Chrome (e.g., browserless, chromedp/headless-shell):

```bash
CHROME_DEVTOOLS_URL=http://your-chrome-host:9222/ ./mini-gotenberg
```

## API Usage

### Convert HTML to PDF

**Endpoint:** `POST /forms/chromium/convert/html`

**Required form field:**

- `index.html` - The main HTML file to convert

**Optional form fields:** See [PDF Options](#pdf-options) below

**Example:**

```bash
curl -X POST http://localhost:3000/forms/chromium/convert/html \
  -F "index.html=@index.html" \
  -o output.pdf
```

**Example with options:**

```bash
curl -X POST http://localhost:3000/forms/chromium/convert/html \
  -F "index.html=@index.html" \
  -F "printBackground=true" \
  -F "landscape=true" \
  -F "header.html=@header.html" \
  -F "footer.html=@footer.html" \
  -o output.pdf
```

### Health Check

**Endpoint:** `GET /health`

```bash
curl http://localhost:3000/health
```

Returns: `OK`

## PDF Options

All options are passed as form fields. Some options can also be provided as form files (e.g., `header.html`, `footer.html`).

### Page Layout

| Option              | Type    | Default  | Description                                      |
| ------------------- | ------- | -------- | ------------------------------------------------ |
| `landscape`         | boolean | `false`  | Use landscape orientation                        |
| `paperWidth`        | string  | `8.5in`  | Paper width (supports: pt, px, in, mm, cm, pc)   |
| `paperHeight`       | string  | `11in`   | Paper height (supports: pt, px, in, mm, cm, pc)  |
| `marginTop`         | string  | `0.39in` | Top margin (supports: pt, px, in, mm, cm, pc)    |
| `marginBottom`      | string  | `0.39in` | Bottom margin (supports: pt, px, in, mm, cm, pc) |
| `marginLeft`        | string  | `0.39in` | Left margin (supports: pt, px, in, mm, cm, pc)   |
| `marginRight`       | string  | `0.39in` | Right margin (supports: pt, px, in, mm, cm, pc)  |
| `preferCssPageSize` | boolean | `false`  | Prefer CSS page size over paper width/height     |
| `scale`             | float   | `1.0`    | Scale factor (must be positive)                  |

### Content and Styling

| Option             | Type    | Default | Description                                                     |
| ------------------ | ------- | ------- | --------------------------------------------------------------- |
| `printBackground`  | boolean | `false` | Print background graphics and colors                            |
| `omitBackground`   | boolean | `false` | Omit default white background (requires `printBackground=true`) |
| `nativePageRanges` | string  | -       | Page ranges to print (e.g., "1-3,5,8-11")                       |
| `singlePage`       | boolean | `false` | Generate single-page PDF with exact content size                |

### Headers and Footers

| Option        | Type | Default | Description              |
| ------------- | ---- | ------- | ------------------------ |
| `header.html` | file | empty   | HTML template for header |
| `footer.html` | file | empty   | HTML template for footer |

Header/footer templates can use the following classes:

- `.date` - Print date
- `.title` - Document title
- `.url` - Document URL
- `.pageNumber` - Current page number
- `.totalPages` - Total number of pages

### Wait and Timing

| Option                 | Type     | Default | Description                                                 |
| ---------------------- | -------- | ------- | ----------------------------------------------------------- |
| `waitDelay`            | duration | `0s`    | Delay before printing (e.g., "1s", "500ms")                 |
| `waitForExpression`    | string   | -       | Wait for JavaScript expression to be true                   |
| `waitForSelector`      | string   | -       | Wait for CSS selector to be visible                         |
| `skipNetworkIdleEvent` | boolean  | `true`  | Skip waiting for network idle (faster but may miss content) |

### Browser Emulation

| Option                  | Type   | Default | Description                                                 |
| ----------------------- | ------ | ------- | ----------------------------------------------------------- |
| `emulatedMediaType`     | string | -       | Media type to emulate: `screen` or `print`                  |
| `emulatedMediaFeatures` | JSON   | -       | Media features (e.g., `{"prefers-color-scheme":"dark"}`)    |
| `userAgent`             | string | -       | Custom user agent string                                    |
| `extraHttpHeaders`      | JSON   | -       | Extra HTTP headers (e.g., `{"Authorization":"Bearer xxx"}`) |
| `cookies`               | string | -       | Cookies (JSON array or string)                              |

### Accessibility

| Option                    | Type    | Default | Description                           |
| ------------------------- | ------- | ------- | ------------------------------------- |
| `generateDocumentOutline` | boolean | `false` | Generate document outline             |
| `generateTaggedPdf`       | boolean | `false` | Generate tagged PDF for accessibility |

## Environment Variables

| Variable              | Default | Description                                                   |
| --------------------- | ------- | ------------------------------------------------------------- |
| `LISTEN`              | `:3000` | Server listen address                                         |
| `REQUEST_TIMEOUT`     | `120s`  | Maximum time for PDF conversion per request                   |
| `MAX_CONCURRENCY`     | `4`     | Maximum number of concurrent conversions                      |
| `CHROME_DEVTOOLS_URL` | -       | Remote Chrome DevTools URL (e.g., `http://browserless:9222/`) |
| `CHROME_BIN`          | -       | Path to local Chrome/Chromium binary                          |

## Architecture

### Browser Management

The service supports two deployment modes:

1. **Local Chrome** - Chromedp launches Chrome/Chromium locally with optimized flags
2. **Remote Chrome** - Connect to an existing Chrome instance via DevTools protocol

Browser instances are lazily initialized on the first conversion request to reduce startup time.

### Concurrency Control

A semaphore-based concurrency limit (`MAX_CONCURRENCY`) controls the number of simultaneous PDF conversions. This prevents resource exhaustion and ensures stable performance.

### Request Processing Flow

1. Parse multipart form data
2. Save uploaded files to temporary directory
3. Parse and validate PDF options
4. Acquire concurrency semaphore
5. Create isolated browser tab context
6. Navigate to HTML file (with `file://` protocol)
7. Execute wait conditions (if any)
8. Apply media emulation and CSS adjustments
9. Print to PDF with specified options
10. Return PDF as attachment

### Stream Handling

The service uses a custom stream reader to efficiently handle Chrome's PDF output stream, which can be base64-encoded or plain text.

## Docker Details

The Docker image is built in two stages:

1. **Builder stage** - Compiles the Go binary with optimizations
2. **Runtime stage** - Uses `chromedp/headless-shell` as base image

The image includes:

- `chromedp/headless-shell` - Lightweight Chrome optimized for headless operations
- `fonts-dejavu` - Additional fonts for better character coverage
- `ca-certificates` - For HTTPS support
- `curl` - For health checks in entrypoint script

### Multi-Architecture Support

Build for specific architectures:

```bash
docker buildx build --platform linux/amd64 -t mini-gotenberg:amd64 .
docker buildx build --platform linux/arm64 -t mini-gotenberg:arm64 .
```

## Error Handling

The service returns appropriate HTTP status codes:

- `400 Bad Request` - Invalid form data or options
- `415 Unsupported Media Type` - Missing or invalid `Content-Type: multipart/form-data`
- `500 Internal Server Error` - Conversion failures
- `503 Service Unavailable` - Chrome not available

Common validation errors:

- Missing `index.html` file
- Invalid `scale` value (must be positive)
- `omitBackground` without `printBackground=true`
- Invalid `emulatedMediaType` (must be `screen`, `print`, or empty)
- Invalid duration or dimension format
- Invalid JSON in `extraHttpHeaders` or `emulatedMediaFeatures`

## Development

### Prerequisites

- Go 1.26 or later
- Chrome/Chromium (for local testing)

### Running Tests

```bash
go test ./...
```

### Building

```bash
# Build for current platform
go build -o mini-gotenberg .

# Build for Linux (for Docker)
CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o mini-gotenberg .
```

### Code Structure

- `main.go` - HTTP server, request handling, browser lifecycle management
- `pdf.go` - PDF conversion logic using chromedp
- `form_parse.go` - Form data parsing and option validation
- `stream_reader.go` - Stream reader for Chrome DevTools protocol
- `Dockerfile` - Multi-stage Docker build
- `docker-entrypoint.sh` - Container startup script

## License

This project is provided as-is for use in your projects.

## Credits

Inspired by [Gotenberg](https://gotenberg.dev/) - A Docker-based stateless API for converting documents to PDF.

Built with [chromedp](https://github.com/chromedp/chromedp) - A faster, simpler way to drive browsers (Chrome, Edge, Safari, etc.) without external dependencies like Selenium or PhantomJS.
