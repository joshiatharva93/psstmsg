import { seal, apiBase, MAX_NOTE_CHARS } from "./crypto.js";

const $ = (id) => document.getElementById(id);
const form = $("compose"), note = $("note"), count = $("count"), err = $("compose-error");
const createBtn = $("create"), result = $("result"), link = $("link"), copyBtn = $("copy");

const fmt = new Intl.NumberFormat();
function updateCount() {
  count.textContent = `${fmt.format(note.value.length)} / ${fmt.format(MAX_NOTE_CHARS)}`;
}
note.addEventListener("input", updateCount);
updateCount();

function showError(msg) {
  err.textContent = msg;
  err.hidden = !msg;
}

const expiryText = { "1h": "1 hour", "1d": "1 day", "7d": "7 days" };

form.addEventListener("submit", async (e) => {
  e.preventDefault();
  showError("");
  const text = note.value;
  const pwOpen = $("pw-box").open;
  const pw = pwOpen ? $("pw").value : "";
  if (!text.trim()) return showError("Write a note first.");
  if (text.length > MAX_NOTE_CHARS) return showError("That note is too long.");
  if (pwOpen && pw !== $("pw2").value) return showError("The passwords don't match.");

  createBtn.disabled = true;
  createBtn.textContent = "Encrypting…";
  try {
    const sealed = await seal(text, pw);
    const expires = $("expires").value;
    const res = await fetch(`${apiBase()}/api/notes`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ id: sealed.id, ciphertext: sealed.ciphertext, verifier: sealed.verifier, password: !!pw, expires }),
    });
    const body = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(body.error || "Couldn't create the note. Please try again.");

    link.value = `${location.origin}/note#${sealed.key}`;
    $("result-info").textContent = pw
      ? `Expires in ${expiryText[expires]} if unread. The reader also needs the password: send it a different way.`
      : `Expires in ${expiryText[expires]} if unread.`;
    // Forget the plaintext and password on this page.
    form.reset();
    updateCount();
    form.hidden = true;
    result.hidden = false;
    link.focus();
    link.select();
  } catch (ex) {
    showError(ex instanceof TypeError ? "Couldn't reach Psst. Check your connection and try again." : ex.message);
  } finally {
    createBtn.disabled = false;
    createBtn.textContent = "Create secret link";
  }
});

copyBtn.addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText(link.value);
  } catch {
    link.select();
    document.execCommand("copy");
  }
  copyBtn.textContent = "Copied";
  setTimeout(() => (copyBtn.textContent = "Copy"), 2000);
});

$("again").addEventListener("click", () => {
  link.value = "";
  result.hidden = true;
  form.hidden = false;
  note.focus();
});
