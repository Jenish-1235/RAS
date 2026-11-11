// The page's only way to RAS: the HTTP API, called as the person whose
// token this tab was given. The token lives in this tab alone and is gone
// when the tab closes.

const KEY = "ras-token";

export const token = {
  get: () => sessionStorage.getItem(KEY) || "",
  set: (value) => sessionStorage.setItem(KEY, value.trim()),
  clear: () => sessionStorage.removeItem(KEY),
};

// Refused is RAS saying it doesn't know the caller.
export class Refused extends Error {}

export async function call(method, path, body) {
  const headers = { Authorization: `Bearer ${token.get()}` };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  let res;
  try {
    res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), cache: "no-store" });
  } catch {
    throw new Error("RAS can't be reached right now.");
  }
  const answer = await res.json().catch(() => ({}));
  if (res.status === 401) throw new Refused(answer.error?.message || "RAS doesn't know that token.");
  if (!res.ok) throw new Error(answer.error?.message || `RAS answered ${res.status}.`);
  return answer;
}

export const get = (path) => call("GET", path);
export const post = (path, body = {}) => call("POST", path, body);
export const remove = (path) => call("DELETE", path);
