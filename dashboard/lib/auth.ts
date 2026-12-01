import { createHmac, timingSafeEqual, createHash } from "node:crypto";
import { cookies } from "next/headers";
const cookieName = "switchboard_session";
function secret() {
  const key = process.env.SESSION_SECRET;
  if (!key || key.length < 32)
    throw new Error("SESSION_SECRET must have at least 32 characters");
  return key;
}
function sign(value: string) {
  return createHmac("sha256", secret()).update(value).digest("hex");
}
export function equal(a: string, b: string) {
  return timingSafeEqual(
    createHash("sha256").update(a).digest(),
    createHash("sha256").update(b).digest()
  );
}
export async function authenticated() {
  const token = (await cookies()).get(cookieName)?.value;
  if (!token) return false;
  const [expiry, signature] = token.split(".");
  return (
    !!signature && Number(expiry) > Date.now() && equal(sign(expiry), signature)
  );
}
export async function setSession() {
  const expiry = String(Date.now() + 12 * 60 * 60 * 1000);
  (await cookies()).set(cookieName, `${expiry}.${sign(expiry)}`, {
    httpOnly: true,
    secure: process.env.COOKIE_SECURE === "true",
    sameSite: "strict",
    path: "/",
    maxAge: 12 * 60 * 60,
  });
}
export async function clearSession() {
  (await cookies()).delete(cookieName);
}
export function sameOrigin(request: Request) {
  const origin = request.headers.get("origin");
  return (
    !!origin &&
    origin === (process.env.DASHBOARD_ORIGIN || new URL(request.url).origin)
  );
}
