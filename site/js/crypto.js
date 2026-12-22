// psst web notes: all encryption happens here, in the browser.
//
// A note is sealed with a random 256-bit key. The key travels only in the link's
// #fragment, which browsers never send to a server. With a password, the key material is
// the random key plus PBKDF2(password), so the link alone isn't enough.
// From that key material, HKDF derives two independent values:
//   - the AES-256-GCM key that encrypts the note
//   - a verifier, which the server stores and checks before it releases (and deletes) the
//     ciphertext. Knowing a note's ID alone can neither read nor destroy it.

const enc = new TextEncoder();
const dec = new TextDecoder();
const PBKDF2_ITERATIONS = 600000;
export const MAX_NOTE_CHARS = 10000;

export function b64uEncode(bytes) {
  let s = "";
  for (let i = 0; i < bytes.length; i++) s += String.fromCharCode(bytes[i]);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function b64uDecode(str) {
  const b64 = str.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((str.length + 3) % 4);
  const s = atob(b64);
  const out = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
  return out;
}

function concat(a, b) {
  const out = new Uint8Array(a.length + b.length);
  out.set(a, 0);
  out.set(b, a.length);
  return out;
}

async function deriveKeys(rawKey, password) {
  let ikm = rawKey;
  if (password) {
    const pw = await crypto.subtle.importKey("raw", enc.encode(password), "PBKDF2", false, ["deriveBits"]);
    const pwBits = await crypto.subtle.deriveBits(
      { name: "PBKDF2", hash: "SHA-256", salt: rawKey, iterations: PBKDF2_ITERATIONS }, pw, 256);
    ikm = concat(rawKey, new Uint8Array(pwBits));
  }
  const base = await crypto.subtle.importKey("raw", ikm, "HKDF", false, ["deriveKey", "deriveBits"]);
  const hkdf = (info) => ({ name: "HKDF", hash: "SHA-256", salt: new Uint8Array(0), info: enc.encode(info) });
  const aesKey = await crypto.subtle.deriveKey(hkdf("psst note v1 encrypt"), base,
    { name: "AES-GCM", length: 256 }, false, ["encrypt", "decrypt"]);
  const verifier = new Uint8Array(await crypto.subtle.deriveBits(hkdf("psst note v1 verify"), base, 256));
  return { aesKey, verifier: b64uEncode(verifier) };
}

// seal encrypts text and returns what to send to the server, plus the key for the link.
export async function seal(text, password) {
  const rawKey = crypto.getRandomValues(new Uint8Array(32));
  const { aesKey, verifier } = await deriveKeys(rawKey, password);
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const ct = new Uint8Array(await crypto.subtle.encrypt({ name: "AES-GCM", iv }, aesKey, enc.encode(text)));
  return { key: b64uEncode(rawKey), ciphertext: b64uEncode(concat(iv, ct)), verifier };
}

// keysFor derives the decryption key and verifier from the link's key (and password).
export async function keysFor(keyStr, password) {
  const rawKey = b64uDecode(keyStr);
  if (rawKey.length !== 32) throw new Error("bad key");
  return deriveKeys(rawKey, password);
}

export async function unseal(aesKey, ciphertext) {
  const data = b64uDecode(ciphertext);
  const pt = await crypto.subtle.decrypt({ name: "AES-GCM", iv: data.slice(0, 12) }, aesKey, data.slice(12));
  return dec.decode(pt);
}

export function apiBase() {
  // Local development serves the API from the same origin as the pages.
  if (location.hostname === "localhost" || location.hostname === "127.0.0.1") return location.origin;
  const meta = document.querySelector('meta[name="psst-api"]');
  return (meta && meta.content) || "https://app.psstmsg.com";
}
