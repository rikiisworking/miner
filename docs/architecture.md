# Architecture

miner is one Go process that serves a small web app to phones on the home network. It
follows ports and adapters: product rules in the middle, everything replaceable at the
edges.

```mermaid
flowchart TB
  subgraph edge["Edges"]
    main["cmd/miner<br/>wiring, settings"]
    http["internal/httpapi<br/>sessions, forms, HTML"]
    web["web/<br/>templates, CSS, capture script"]
  end
  subgraph core["internal/app"]
    rules["MiningApp<br/>Unlock · IngestPage · AnalyzeSentence<br/>AddUnknown · ListQueue · ExportMarkdown · ClearAll"]
  end
  subgraph ports["internal/ports"]
    p1[PinAuth]
    p2[OcrEngine]
    p3[JapaneseAnalyzer]
    p4[QueueStore]
  end
  main --> http --> rules
  http --- web
  rules --> p1 & p2 & p3 & p4
  p1 -.- a1["pinauth.Static"]
  p2 -.- a2["ocr.NDL · Recorded · Static"]
  p3 -.- a3["analyzer.Kagome · Stub"]
  p4 -.- a4["queuestore.File · Mem"]
```

**The one rule:** if a decision can be tested without HTTP, it belongs in
`internal/app`. Handlers translate requests and errors, nothing more.

## From photo to sentence

```mermaid
sequenceDiagram
  participant P as Phone
  participant H as httpapi
  participant A as MiningApp
  participant W as OCR worker

  P->>P: rotate upright, shrink, JPEG
  P->>H: POST /ingest
  H->>A: IngestPage(image)
  A->>W: Recognize
  W-->>A: text, line boxes
  A->>A: clean up, split sentences, locate them
  A-->>P: sentences with boxes
  P->>H: POST /analyze (tapped sentence)
  H->>A: AnalyzeSentence
  A-->>P: furigana, word list, pass id
```

1. **Clean up** (`NormalizePageText`). OCR of vertical text likes to put spaces between
   glyphs; Japanese has none.
2. **Split** (`SplitSentences`). On 。！？ with any closing brackets attached, and
   between two lines of dialogue (」 then 「), where novels print no 。. Other line
   breaks are removed, because they are layout: a word may wrap from the foot of one
   column to the head of the next.
3. **Locate** (`MapLinesToSentenceRegions`). OCR gives one box per printed line. The
   lines are joined into a stream, each sentence is found in it, and every line it
   touches is cut in proportion to its characters. Japanese type sits on a grid, so
   this lands on the right glyph. Boxes are fractions of the image, independent of
   screen size.
4. **Analyze** (`AnalyzeSentence`). Kagome tokenizes. `Furigana` places readings above
   kanji only. The word list keeps content words that contain kanji.

One page is read at a time, for at most 60 seconds. A photo exists only in memory and
in a temporary file that is deleted when the worker is done with it.

## The OCR worker

NDLOCR-Lite is Python and takes seconds to load, so miner keeps one worker process alive
and speaks JSON lines to it:

```json
{"ready": true}
{"id": "1", "image_path": "/tmp/miner-ocr-123.jpg"}
{"id": "1", "ok": true, "text": "…", "img_width": 1080, "img_height": 1520,
 "lines": [{"text": "…", "x": 908, "y": 215, "w": 42, "h": 1118}]}
```

A blocked pipe read cannot be cancelled, so a goroutine owns the pipe and forwards
replies over a channel. Every wait is then a `select` that also watches the deadline.
The model cannot be interrupted mid-page either, so running out of time kills the
process, and the next page starts a new one. A worker that crashed between pages is
replaced and the page retried once.

## Saving words: the pass protocol

Words belong to the sentence they were found in. The first saved word creates the queue
entry, but on a phone people tap two words before the first response returns, and both
requests would create one.

So every analysis carries an ephemeral **pass id**, and the first save under a pass binds
it to a new entry while holding a lock. Everything after that appends.

```mermaid
sequenceDiagram
  participant P as Phone
  participant A as MiningApp
  participant Q as Queue

  P->>A: AnalyzeSentence
  A-->>P: words, pass P1
  par two quick taps
    P->>A: AddUnknown 本名, pass P1
    P->>A: AddUnknown 打ち明け, pass P1
  end
  A->>Q: Create entry (first to arrive)
  A->>Q: Append to the same entry
```

Reading the same sentence again is a new pass and a new entry; entries are never merged by
text. “Clear all” drops the queue and the bindings under the same lock, so a tap that races
with it cannot resurrect a deleted entry.

## What is stored

| Data | Lifetime |
|---|---|
| Saved sentences and words | `queue.json`, readable by the owner only, replaced atomically |
| Unlocked sessions, pass ids | Memory, until miner stops |
| Photos | Until the page has been read |

## HTTP

| Route | |
|---|---|
| `GET /` | PIN page, or home when unlocked |
| `POST /unlock` | PIN → session. Ten failures per minute and address |
| `GET /home` · `GET /capture` · `GET /queue` | The three screens |
| `POST /ingest` | Photo → `{candidates, regions, img_w, img_h}` (JSON) |
| `POST /analyze` | Sentence → furigana and words (HTML fragment) |
| `POST /unknowns` | Save a word (HTML fragment) |
| `GET /export` | The queue as Markdown; does not change it |
| `POST /queue/clear` | Empty the queue |

## Security

miner is meant for a home network. A shared PIN keeps other people on it out; it is not
built to be a public service.

- Session cookies are `HttpOnly` and `SameSite=Lax`, and the session id changes on unlock.
- Pages load nothing from elsewhere, and the content security policy enforces it.
- Failures reach the browser as generic messages; the cause goes to the log.
- Over Wi‑Fi the connection is plain HTTP. `make run-tunnel` adds HTTPS but makes the PIN
  page public while it runs; see [the warning](setup.md#in-page-camera-over-https).
