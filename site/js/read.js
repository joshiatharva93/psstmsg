import { keysFor, unseal, apiBase } from "./crypto.js";

const $ = (id) => document.getElementById(id);
const states = ["st-loading", "st-invalid", "st-gone", "st-ready", "st-open"];
function show(id) {
  for (const s of states) $(s).hidden = s !== id;
}

// Link format: /n#<id>.<key>. Both live in the fragment, so neither reaches any server
// when the page loads, and link previews can't open the note.
const [id, key] = location.hash.slice(1).split(".");
const api = apiBase();
let needsPassword = false;

function showError(msg) {
  $("read-error").textContent = msg;
  $("read-error").hidden = !msg;
}

async function init() {
  if (!/^[a-z2-7]{26}$/.test(id || "") || !/^[A-Za-z0-9_-]{43}$/.test(key || "")) return show("st-invalid");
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
    showError("Couldn't reach psst. Check your connection and reload the page.");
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
    history.replaceState(null, "", "/n");
    show("st-open");
    $("note").focus();
  } catch (ex) {
    if (ex instanceof TypeError) showError("Couldn't reach psst. Check your connection and try again.");
    else if (ex && ex.name === "OperationError") showError("Couldn't decrypt the note.");
    else showError((ex && ex.message) || "Something went wrong. Please try again.");
  } finally {
    btn.disabled = false;
    btn.textContent = "Reveal note";
  }
});

$("copy").addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText($("note").value);
  } catch {
    $("note").select();
    document.execCommand("copy");
  }
  $("copy").textContent = "Copied";
  setTimeout(() => ($("copy").textContent = "Copy"), 2000);
});

// A different link pasted into this tab only changes the fragment: start over for it.
window.addEventListener("hashchange", () => location.reload());

init();
