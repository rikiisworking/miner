# Context

The working vocabulary of this repo. Use these words in code, tests, and docs. How the
pieces fit together is in [docs/architecture.md](docs/architecture.md).

**miner** turns photographed pages of Japanese novels into a list of unknown words, each
kept with its sentence.

## Domain

| Term | Meaning |
|---|---|
| **Page** | One photographed book page. Exists only while it is being read. |
| **Candidate** | A sentence found on the page, offered for picking. |
| **Region** | Where a candidate sits on the photo: one **box** per printed line it touches, as fractions of the image. |
| **Content word** | A token worth learning: a noun, verb, adjective, or similar, containing kanji. Particles, auxiliaries, and pure kana are left out. |
| **Surface** | A word exactly as printed, inflection included. This is what gets saved, never the dictionary form. |
| **Reading** | Kana for a surface. **Furigana** is that reading placed over the kanji only. |
| **Unknown** | A surface the reader marked. |
| **Pass** | One analysis of one sentence. Its **pass id** ties quick taps to a single entry and is never stored. |
| **Entry** | A saved sentence with its unknowns, in tap order. A new pass makes a new entry, even for identical text. |
| **Queue** | All entries, ordered by when their first unknown was saved. |
| **Export** | The queue as a nested Markdown list. Never changes the queue. |
| **Clear all** | The only way to remove entries. |

The interface says “saved words” for the queue and “word” for an unknown.

Not part of this product, so avoid the terms: card, deck, review, lemma, translation.

## Code

| Term | Meaning |
|---|---|
| **MiningApp** | The facade in `internal/app` that owns every product rule. |
| **Port** | An interface MiningApp depends on: PinAuth, OcrEngine, JapaneseAnalyzer, QueueStore. |
| **Adapter** | An implementation of a port, or the HTTP layer on the other side. |
| **Worker** | The long-lived Python process that runs NDLOCR-Lite. |

## Rules that hold everywhere

1. A decision that can be tested without HTTP belongs in MiningApp.
2. Adapters return what the engine said. Cleaning up text is a product rule.
3. Photos are never kept. Nothing about a page is stored until a word is saved.
4. Everything runs locally: no cloud OCR, no dictionary or translation service.
