// The capture page: photograph → read → pick a sentence → mark words.
//
//   live     camera preview, or just the photo picker when there is no camera
//   reading  preparing the photo, then showing it while the server runs OCR
//   frozen   photo with its sentences tappable
//   detail   sentence sheet open above the frozen photo
//
// The server owns every rule. This script moves images and taps around.

const $ = (id) => document.querySelector(`[data-testid="${id}"]`);

const stage = $("capture-page");
const video = $("camera-video");
const frame = $("page-frame");
const photo = $("freeze-image");
const boxes = $("sentence-boxes");
const chips = $("sentence-chips");
const errorBox = $("camera-error");
const statusBox = $("capture-status");
const hint = $("capture-hint");
const controls = $("capture-controls");
const shutter = $("camera-shutter");
const photoInput = $("photo-input");
const sheet = $("sentence-detail");
const sheetBody = $("analyze-result");

const SAMPLE_URL = "/static/sample/kokoro.jpg";
const MAX_EDGE = 3000; // plenty for OCR, and well under the server's 10 MB limit
const JPEG_QUALITY = 0.9;
const BUSY_ATTEMPTS = 8;
const UNREACHABLE = "Could not reach miner. Is the computer still on?";

const isDemo = "demo" in stage.dataset;

let mode = "live";
let stream = null;
let cameraRequest = 0; // the latest startCamera; older ones give up
let reading = null; // AbortController of the page being read
let analyzing = null; // AbortController of the sentence being analyzed
let picked = null; // element of the sentence whose sheet is open
const sheets = new Map(); // sentence element → its sheet, so reopening keeps the marks

// --- Screen state ---------------------------------------------------------

function setMode(next) {
  mode = next;
  stage.dataset.mode = next;
  stage.classList.toggle("is-reading", next === "reading");
  frame.hidden = next === "live" || next === "reading"; // showPhoto reveals it
  controls.hidden = next !== "live" || isDemo;
  hint.hidden = next !== "frozen" && next !== "detail";
  setStatus(next === "reading" ? "Reading the page…" : "");
}

function setStatus(text) {
  statusBox.textContent = text;
  statusBox.hidden = !text;
}

function showError(text) {
  errorBox.textContent = text;
  errorBox.hidden = !text;
}

// --- Camera ---------------------------------------------------------------

const CAMERA_ERRORS = {
  NotAllowedError: "Camera access is blocked for this site. You can still choose a photo.",
  NotFoundError: "No camera found. You can still choose a photo.",
  NotReadableError: "Another app is using the camera. Close it, or choose a photo.",
};

function showCamera(available) {
  video.hidden = !available;
  shutter.hidden = !available;
  controls.classList.toggle("no-camera", !available);
}

async function startCamera() {
  stopCamera();
  const request = cameraRequest;
  // Browsers expose the camera only over HTTPS or on localhost. On a plain
  // http:// LAN address the photo picker takes its place, and on a phone that
  // offers the native camera anyway.
  if (!navigator.mediaDevices?.getUserMedia) return;
  try {
    const opened = await navigator.mediaDevices.getUserMedia({
      audio: false,
      video: { facingMode: { ideal: "environment" }, width: { ideal: 1920 }, height: { ideal: 1080 } },
    });
    if (mode !== "live" || request !== cameraRequest) {
      // Something else happened while the permission prompt was up.
      opened.getTracks().forEach((track) => track.stop());
      return;
    }
    stream = opened;
    video.srcObject = opened;
    showCamera(true);
  } catch (err) {
    // Do not cover up the reason the last page failed.
    if (mode === "live" && request === cameraRequest && errorBox.hidden) showError(CAMERA_ERRORS[err.name] ?? "The camera did not open. You can still choose a photo.");
  }
}

function stopCamera() {
  cameraRequest++;
  stream?.getTracks().forEach((track) => track.stop());
  stream = null;
  video.srcObject = null;
  showCamera(false);
}

// --- Getting an image -----------------------------------------------------

// toJPEG redraws an image upright and at a sensible size. Phone photos arrive
// rotated, very large, or as HEIC; after this they are none of those.
function toJPEG(source, width, height) {
  const scale = Math.min(1, MAX_EDGE / Math.max(width, height));
  const canvas = document.createElement("canvas");
  canvas.width = Math.round(width * scale);
  canvas.height = Math.round(height * scale);
  canvas.getContext("2d").drawImage(source, 0, 0, canvas.width, canvas.height);
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error("encode failed"))), "image/jpeg", JPEG_QUALITY);
  });
}

function takePhoto() {
  if (!video.videoWidth) {
    showError("The camera is still starting. Try again in a moment.");
    return;
  }
  readPage(() => toJPEG(video, video.videoWidth, video.videoHeight), "The camera image could not be used. Try again.");
}

function choosePhoto(file) {
  readPage(async () => {
    const bitmap = await createImageBitmap(file, { imageOrientation: "from-image" });
    try {
      return await toJPEG(bitmap, bitmap.width, bitmap.height);
    } finally {
      bitmap.close();
    }
  }, "That file could not be opened as a photo.");
}

function openSample() {
  readPage(async () => {
    const res = await fetch(SAMPLE_URL);
    if (!res.ok) throw new Error("sample missing");
    return res.blob();
  }, "The sample page could not be loaded.");
}

// --- Reading a page -------------------------------------------------------

async function showPhoto(blob) {
  if (photo.src) URL.revokeObjectURL(photo.src);
  photo.src = URL.createObjectURL(blob);
  await photo.decode();
  frame.style.setProperty("--ratio", photo.naturalWidth / photo.naturalHeight);
}

// readPage gets an image and has it read. The mode changes before the first
// await, so a second tap finds nothing to press, and every await is followed by a
// check that Back has not moved on in the meantime.
async function readPage(getImage, imageProblem) {
  if (mode !== "live") return;
  const { signal } = (reading = new AbortController());
  showError("");
  setMode("reading");

  let failure = imageProblem;
  try {
    const blob = await getImage();
    if (signal.aborted) return;
    await showPhoto(blob);
    if (signal.aborted) return;
    frame.hidden = false;
    stopCamera();

    failure = UNREACHABLE;
    const res = await ingest(blob, signal);
    const page = await res.json();
    if (signal.aborted) return;
    if (res.ok) {
      showSentences(page);
      setMode("frozen");
      return;
    }
    failure = page.error;
  } catch {
    // failure already says what went wrong
  }
  if (signal.aborted) return;
  goLive();
  showError(failure);
}

// ingest uploads the photo. The server reads one page at a time and finishes one
// even after Back was pressed, so "busy" usually passes within seconds.
async function ingest(blob, signal) {
  for (let attempt = 1; ; attempt++) {
    const form = new FormData();
    form.append("image", blob, "page.jpg");
    const res = await fetch("/ingest", { method: "POST", headers: { Accept: "application/json" }, body: form, signal });
    if (res.status !== 409 || attempt === BUSY_ATTEMPTS) return res;
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
}

function goLive() {
  reading?.abort();
  analyzing?.abort();
  showError("");
  clearSentences();
  setMode("live");
  if (!isDemo) startCamera();
}

// --- Sentences ------------------------------------------------------------

function clearSentences() {
  boxes.replaceChildren();
  chips.replaceChildren();
  chips.hidden = true;
  sheets.clear();
}

function showSentences({ candidates, regions }) {
  boxes.replaceChildren(...regions.map(regionElement));
  // Sentences that could not be placed on the photo are still worth offering.
  const placed = new Set(regions.map((region) => region.text));
  const unplaced = candidates.filter((text) => !placed.has(text));
  chips.replaceChildren(...unplaced.map(chipElement));
  chips.hidden = unplaced.length === 0;
}

function regionElement({ text, boxes }) {
  const region = document.createElement("div");
  region.className = "region";
  region.dataset.testid = "sentence-region";
  region.role = "button";
  region.tabIndex = 0;
  region.ariaLabel = text;
  region.lang = "ja";
  for (const box of boxes) {
    const span = document.createElement("span");
    span.dataset.testid = "sentence-box";
    span.style.left = `${box.x * 100}%`;
    span.style.top = `${box.y * 100}%`;
    span.style.width = `${box.w * 100}%`;
    span.style.height = `${box.h * 100}%`;
    region.append(span);
  }
  region.addEventListener("click", () => pickSentence(text, region));
  region.addEventListener("keydown", (event) => {
    if (event.key !== "Enter" && event.key !== " ") return;
    event.preventDefault();
    pickSentence(text, region);
  });
  return region;
}

function chipElement(text) {
  const chip = document.createElement("button");
  chip.type = "button";
  chip.dataset.testid = "sentence-chip";
  chip.lang = "ja";
  chip.textContent = text;
  chip.addEventListener("click", () => pickSentence(text, chip));
  return chip;
}

async function pickSentence(text, element) {
  if (mode !== "frozen") return;
  analyzing?.abort(); // the latest tap wins
  const { signal } = (analyzing = new AbortController());
  showError("");
  if (!sheets.has(element)) {
    try {
      const res = await fetch("/analyze", {
        method: "POST",
        headers: { "HX-Request": "true" },
        body: new URLSearchParams({ sentence: text }),
        signal,
      });
      if (res.status >= 502) throw new Error("answered by a proxy, not by miner");
      const html = await res.text(); // server-rendered, escaped fragment
      if (signal.aborted) return;
      sheetBody.innerHTML = html;
      htmx.process(sheetBody);
      if (res.ok) sheets.set(element, [...sheetBody.childNodes]);
    } catch {
      if (!signal.aborted) showError(UNREACHABLE);
      return;
    }
  } else {
    sheetBody.replaceChildren(...sheets.get(element));
  }
  picked = element;
  openSheet();
}

// --- Sentence sheet -------------------------------------------------------

// The open sheet is a history entry, so the phone's back gesture closes it
// rather than losing the page.
function openSheet() {
  setMode("detail");
  sheet.showModal();
  sheet.scrollTop = 0;
  history.pushState({ sheet: true }, "");
}

function closeSheet() {
  history.back();
}

window.addEventListener("popstate", () => {
  if (mode !== "detail") return;
  setMode("frozen");
  sheet.close();
});
// Escape closes the dialog by itself; the history entry still has to go.
sheet.addEventListener("close", () => {
  if (mode === "detail") closeSheet();
});
sheet.addEventListener("click", (event) => {
  if (event.target === sheet) closeSheet(); // backdrop
});

// A saved word is highlighted in the list and in the sentence above it.
sheetBody.addEventListener("htmx:afterRequest", (event) => {
  if (!event.detail.successful) {
    sheets.delete(picked); // reopening starts over
    return;
  }
  const button = event.detail.elt.querySelector("[data-surface]");
  const surface = button?.dataset.surface;
  if (!surface) return;
  for (const word of sheetBody.querySelectorAll(".word")) {
    if (word.dataset.surface === surface) word.classList.add("is-saved");
  }
  for (const token of sheetBody.querySelectorAll("[data-token]")) {
    if (token.dataset.token === surface) token.classList.add("is-marked");
  }
  picked?.classList.add("is-mined");
});

// --- Wiring ---------------------------------------------------------------

shutter.addEventListener("click", takePhoto);
photoInput.addEventListener("change", () => {
  const [file] = photoInput.files;
  photoInput.value = ""; // so choosing the same photo again still fires
  if (file) choosePhoto(file);
});
$("detail-back").addEventListener("click", closeSheet);
$("capture-back").addEventListener("click", () => {
  if (mode === "live" || isDemo) location.href = "/home";
  else goLive();
});
window.addEventListener("pagehide", stopCamera);
// The browser's own Back can restore this page as it was left: camera off.
window.addEventListener("pageshow", (event) => {
  if (event.persisted && mode === "live") goLive();
});

if (isDemo || new URLSearchParams(location.search).has("sample")) openSample();
else goLive();
