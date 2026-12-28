# Development

```bash
make help          # every target
make demo          # run from source with the sample page
make test          # everything that needs no OCR install
make lint          # vet, gofmt, staticcheck, ineffassign, deadcode
```

`make lint` needs three tools:

```bash
go install honnef.co/go/tools/cmd/staticcheck@v0.7.0
go install github.com/gordonklaus/ineffassign@v0.2.0
go install golang.org/x/tools/cmd/deadcode@v0.48.0
```

To edit the interface without rebuilding, run
`MINER_WEB_ROOT=$PWD/web make demo`. CSS and scripts reload with the page; templates
are parsed at startup.

## Layout

```
cmd/miner/            entry point, settings, demo mode
internal/app/         product rules; start reading here
internal/ports/       the four interfaces the rules depend on
internal/adapters/    OCR, analyzer, queue file, PIN
internal/httpapi/     routes, sessions, HTML and JSON
internal/ocrtest/     loads the OCR fixtures
web/                  templates, stylesheet, scripts, sample page (embedded)
scripts/              OCR worker, OCR installer, tunnel launcher
e2e/                  headless-browser tests
testdata/ocr/         55 synthetic page images
docs/                 setup, architecture, and this page
```

## Tests

| Layer | Where | Proves |
|---|---|---|
| Rules | `internal/app` | Sentences, regions, furigana, queue, races |
| Adapters | `internal/adapters` | Worker crashes, hangs, and timeouts, using small fake workers |
| HTTP | `internal/httpapi` | Sessions, error mapping, escaping |
| Browser | `e2e` | Real taps on real pages, with a simulated camera |
| Real OCR | `make ocr-contract` | NDLOCR-Lite against the page images |

`make test` runs the first four. Browser tests download Chromium on first use and share
one instance. Tests of the real engine skip themselves when it is not installed.

New behaviour starts with a test at the lowest layer that can express it.

## Regenerating assets

`make screenshots` retakes the README images from the running app. They look right only
with a Japanese serif font installed, such as Shippori Mincho.

`web/static/sample/kokoro.ocr.json` is unedited output of the real engine for
`kokoro.jpg`. If you change the picture, a test fails until you record it again and
update the checksum there:

```bash
echo '{"id":"1","image_path":"'$PWD'/web/static/sample/kokoro.jpg"}' |
  MINER_NDL_ROOT=$PWD/.deps/ndlocr-lite \
  .deps/ndlocr-lite/.venv/bin/python scripts/ndl_ocr_worker.py |
  grep '"ok"' > web/static/sample/kokoro.ocr.json
```

The OCR fixtures have [their own notes](../testdata/ocr/README.md).
