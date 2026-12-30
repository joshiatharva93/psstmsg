// "What our server sees": seals the note as it is typed and shows the request our
// server would receive, so visitors can see it only ever gets ciphertext.
//
// The preview runs the same seal() as the real note, with a throwaway key that is
// discarded right away. Nothing in this file talks to the network. The real note is
// sealed again with a fresh key by compose.js; once stored, this panel shows that
// exact request.
import { seal } from "./crypto.js";

const $ = (id) => document.getElementById(id);
const note = $("note"), expires = $("expires"), pwBox = $("pw-box");
const out = $("sv-cipher"), state = $("sv-state"), foot = $("sv-foot");
const MAX_SHOWN = 900; // characters of ciphertext to draw; the box fades out past its height

const emptyHTML = out.innerHTML;
const defaultFoot = foot.textContent;
let pending = false;

function setState(label, cls) {
  state.textContent = label;
  state.className = "sv-state" + (cls ? " " + cls : "");
}

function row(name, value, cls) {
  const d = document.createElement("div");
  d.className = "sv-row" + (cls ? " " + cls : "");
  const k = document.createElement("span");
  k.className = "sv-k";
  k.textContent = name;
  const v = document.createElement("span");
  v.className = "sv-v";
  v.textContent = value;
  d.append(k, v);
  return d;
}

function show(req) {
  const head = document.createElement("div");
  head.className = "sv-row sv-req";
  head.textContent = "POST /api/notes";
  const ct = req.ciphertext.length > MAX_SHOWN ? req.ciphertext.slice(0, MAX_SHOWN) : req.ciphertext;
  out.replaceChildren(
    head,
    row("id", req.id),
    row("password", String(req.password)),
    row("expires", req.expires),
    row("verifier", req.verifier),
    row("ciphertext", ct, "sv-ct"),
  );
  out.classList.remove("tick");
  void out.offsetWidth; // restart the flash animation
  out.classList.add("tick");
}

async function render() {
  pending = false;
  const text = note.value;
  if (!text) {
    out.innerHTML = emptyHTML;
    setState("waiting");
    return;
  }
  // No password here: PBKDF2 runs 600k rounds and would lag every keystroke.
  const sealed = await seal(text, "");
  if (note.value !== text) return; // a newer keystroke will render
  show({ id: sealed.id, password: pwBox.open, expires: expires.value, verifier: sealed.verifier, ciphertext: sealed.ciphertext });
  setState("encrypted", "on");
}

function schedule() {
  if (pending) return;
  pending = true;
  requestAnimationFrame(render);
}
note.addEventListener("input", schedule);
expires.addEventListener("change", schedule);
pwBox.addEventListener("toggle", schedule);

// compose.js announces the stored note and the reset back to an empty form.
document.addEventListener("psst:sealed", (e) => {
  show(e.detail);
  setState("stored", "on");
  foot.textContent = "This is exactly what we stored. Without the key in your link it can't be read, and it's deleted after one read.";
});
document.addEventListener("psst:reset", () => {
  out.innerHTML = emptyHTML;
  foot.textContent = defaultFoot;
  setState("waiting");
});
