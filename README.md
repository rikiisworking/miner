<div align="center">

<img src="web/static/icon.svg" width="72" alt="">

# miner

**Photograph a page of a Japanese novel, tap the words you don’t know, keep them with their sentence.**

[![CI](https://github.com/rikiisworking/miner/actions/workflows/ci.yml/badge.svg)](https://github.com/rikiisworking/miner/actions/workflows/ci.yml)
[![Go](https://img.shields.io/github/go-mod/go-version/rikiisworking/miner)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-0c6447)](LICENSE)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/flow-dark.png">
  <img src="docs/images/flow-light.png" alt="Four phone screens: the home page; a photographed vertical page with each sentence highlighted; one sentence with furigana and a list of its words, two of them saved; the saved words, highlighted in their sentences.">
</picture>

</div>

Looking up a word while reading is easy. Turning it into something you can study
later is not: you retype the sentence, copy the word, and lose your place in the
book. miner does that part. Your phone is the camera, your own computer does the
reading, and what comes out is a Markdown list ready for Anki or your notes.

Page recognition and text analysis run on your computer. There is no cloud OCR, no
account, and no photo is kept.

## Try it

You need [Go](https://go.dev/dl/) 1.25 or newer. The demo reads a bundled page, the
opening of Natsume Sōseki’s *Kokoro*, so there is nothing else to install:

```bash
go run github.com/rikiisworking/miner/cmd/miner@latest -demo
```

Open <http://127.0.0.1:8080> and enter the PIN `demo`. If port 8080 is taken, put
`MINER_ADDR=127.0.0.1:8081` in front of the command.

## Use it with your own books

```bash
git clone https://github.com/rikiisworking/miner && cd miner
make ocr-install        # once: downloads the OCR engine into .deps/
cp .env.example .env    # then set MINER_PIN
make run
```

Open the address it prints on a phone on the same Wi‑Fi. Runs on Linux and macOS,
on the CPU. [Setup](docs/setup.md) covers requirements, phone access, HTTPS, and
every setting.

## How it works

```mermaid
flowchart LR
  phone["Phone browser<br/>HTMX + a little JS"] -->|photo, taps| http
  subgraph computer["Your computer"]
    http["httpapi<br/>Fiber"] --> app["app<br/>all product rules"]
    app --> ocr["OCR<br/>NDLOCR-Lite worker"]
    app --> ja["Analyzer<br/>Kagome"]
    app --> store["Queue<br/>JSON file"]
  end
```

One Go binary with its web page embedded. Product rules live in `internal/app` and
reach the outside only through four small interfaces, so every rule can be tested
without a browser, a camera, or an OCR install.

Some of the more interesting problems:

- **Words that wrap between columns.** Vertical text breaks lines anywhere, even
  inside a word. Read line by line, 布団 (futon) becomes 布 (cloth) and 団 (group).
  Lines are rejoined [before analysis](internal/app/split_sentences.go), so you
  save the word the author wrote.
- **Tapping a sentence, not a rectangle.** OCR reports one box per printed line, but
  sentences start and stop mid-column.
  [Each line is cut](internal/app/sentence_regions.go) at the character where the
  sentence changes, and the highlight follows the text around the corner.
- **Furigana where books put it.** The analyzer gives one reading per word.
  [Aligning it](internal/app/furigana.go) against the kana already printed puts
  打(う)ち明(あ)け over the kanji only, and leaves ambiguous cases whole.
- **A Python model inside a Go server.** The OCR models take seconds to load, so they
  stay warm in [a long-lived worker](internal/adapters/ocr/worker.go) that can be
  timed out, cancelled, and replaced without taking the server with it.
- **Fast taps, one entry.** Several words tapped at once must end up under one
  sentence. [A pass id](docs/architecture.md#saving-words-the-pass-protocol) ties
  them together, even when the first requests race.

More in [docs/architecture.md](docs/architecture.md).

## What you get

```markdown
- だからここでもただ先生と書くだけで本名は打ち明けない。
  - 本名
  - 打ち明け
```

miner deliberately stops there. It does not translate, define, or schedule reviews;
your dictionary and Anki already do that well.

## Limits

- Recognition makes mistakes, more so on tilted, dark, or blurry photos, and there is
  no way to correct the text in the app. The demo page has one: a missing 「.
- Words come from an automatic analyzer. Rare or old spellings may be split oddly or
  lack a reading.
- A word saved by mistake can only be removed by clearing the whole list, or by editing
  the exported file.
- Chapter headings run into the sentence that follows them, and so does dialogue when
  its brackets are misread.

## Development

```bash
make demo          # run from source with the sample page
make test          # unit, HTTP, and headless-browser tests; no OCR needed
make ocr-contract  # the real OCR engine against 55 page images
```

[docs/development.md](docs/development.md) explains the test layers and code layout,
and [CONTEXT.md](CONTEXT.md) defines the vocabulary used in the code.

## Credits

Page recognition is [NDLOCR-Lite](https://github.com/ndl-lab/ndlocr-lite) by NDL Lab,
National Diet Library of Japan (国立国会図書館), CC BY 4.0. Word analysis is
[Kagome](https://github.com/ikawaha/kagome) with the MeCab IPA dictionary. The sample
page is set in [Shippori Mincho](https://fonts.google.com/specimen/Shippori+Mincho);
its text is in the public domain.

miner itself is [MIT licensed](LICENSE).
