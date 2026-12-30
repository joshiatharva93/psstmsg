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

// replay restarts a one-shot CSS animation class on el.
function replay(el, cls) {
  el.classList.remove(cls);
  void el.offsetWidth;
  el.classList.add(cls);
}

// "Write a note" buttons further down scroll back up and put the cursor in the note.
for (const a of document.querySelectorAll("[data-focus-note]")) {
  a.addEventListener("click", (e) => {
    e.preventDefault();
    const target = form.hidden ? $("again") : note;
    target.scrollIntoView({ block: "center" });
    target.focus({ preventScroll: true });
  });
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
    document.dispatchEvent(new CustomEvent("psst:sealed", { detail: { id: sealed.id, password: !!pw, expires, verifier: sealed.verifier, ciphertext: sealed.ciphertext } }));
    updateCount();
    form.hidden = true;
    result.hidden = false;
    replay(result, "appear");
    replay(link, "flash");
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
  copyBtn.textContent = "Copied ✓";
  copyBtn.classList.add("done");
  setTimeout(() => {
    copyBtn.textContent = "Copy";
    copyBtn.classList.remove("done");
  }, 2000);
});

$("again").addEventListener("click", () => {
  link.value = "";
  result.hidden = true;
  form.hidden = false;
  replay(form, "appear");
  document.dispatchEvent(new Event("psst:reset"));
  note.focus();
});
