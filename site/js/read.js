import { keysFor, unseal, apiBase, parseLink } from "./crypto.js";

const $ = (id) => document.getElementById(id);
const states = ["st-loading", "st-invalid", "st-gone", "st-ready", "st-open"];
function show(id) {
  for (const s of states) $(s).hidden = s !== id;
}

// Link format: /note#<key>, or /n#<id>.<key> for older links (redirected here). The key
// lives in the fragment, so it never reaches any server, and link previews can't open
// the note.
let id = "", key = "";
const api = apiBase();
let needsPassword = false;

function showError(msg) {
  $("read-error").textContent = msg;
  $("read-error").hidden = !msg;
}

async function init() {
  const link = await parseLink(location.hash.slice(1)).catch(() => null);
  if (!link) return show("st-invalid");
  ({ id, key } = link);
  try {
    const res = await fetch(`${api}/api/notes/${id}`);
    if (res.status === 404) return show("st-gone");
    if (!res.ok) throw new Error();
    needsPassword = !!(await res.json()).password;
    $("pw-field").hidden = !needsPassword;
    show("st-ready");
    if (needsPassword) $("pw").focus();
  } catch {
    show("st-ready");
    showError("Couldn't reach Psst. Check your connection and reload the page.");
    $("reveal").disabled = true;
  }
}

$("st-ready").addEventListener("submit", async (e) => {
  e.preventDefault();
  showError("");
  const pw = needsPassword ? $("pw").value : "";
  if (needsPassword && !pw) return showError("Enter the password.");
  const btn = $("reveal");
  btn.disabled = true;
  btn.textContent = "Opening…";
  try {
    const { aesKey, verifier } = await keysFor(key, pw);
    const res = await fetch(`${api}/api/notes/${id}/open`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ verifier }),
    });
    const body = await res.json().catch(() => ({}));
    if (res.status === 404) return show("st-gone");
    if (res.status === 403) {
      if (!body.attempts_left) return show("st-gone");
      $("pw").value = "";
      $("pw").focus();
      const n = body.attempts_left;
      return showError(needsPassword
        ? `Wrong password. ${n} ${n === 1 ? "try" : "tries"} left before the note is deleted.`
        : "This link doesn't match the note. Ask the sender to copy it again, whole.");
    }
    if (!res.ok) throw new Error(body.error || "Something went wrong. Please try again.");

    $("note").value = await unseal(aesKey, body.ciphertext);
    // The note is gone from the server; drop the key from the address bar and history too.
    history.replaceState(null, "", "/note");
    await burn($("st-ready"));
    show("st-open");
    $("st-open").classList.add("appear");
    $("note").focus();
  } catch (ex) {
    if (ex instanceof TypeError) showError("Couldn't reach Psst. Check your connection and try again.");
    else if (ex && ex.name === "OperationError") showError("Couldn't decrypt the note.");
    else showError((ex && ex.message) || "Something went wrong. Please try again.");
  } finally {
    btn.disabled = false;
    btn.textContent = "Reveal note";
  }
});

// burn plays the sealed card's burn-away animation and resolves when it ends (at once
// for reduced motion, where the animation is turned off).
function burn(el) {
  if (matchMedia("(prefers-reduced-motion: reduce)").matches) return Promise.resolve();
  return new Promise((resolve) => {
    el.addEventListener("animationend", resolve, { once: true });
    setTimeout(resolve, 1200); // in case animationend never fires
    el.classList.add("burn");
  });
}

$("copy").addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText($("note").value);
  } catch {
    $("note").select();
    document.execCommand("copy");
  }
  $("copy").textContent = "Copied ✓";
  $("copy").classList.add("done");
  setTimeout(() => {
    $("copy").textContent = "Copy";
    $("copy").classList.remove("done");
  }, 2000);
});

// A different link pasted into this tab only changes the fragment: start over for it.
window.addEventListener("hashchange", () => location.reload());

init();
