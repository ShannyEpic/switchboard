import { limitedText } from "@/lib/body";
import { clearSession, equal, sameOrigin, setSession } from "@/lib/auth";
export const runtime = "nodejs";
// Local single-instance throttle. Use an identity-aware edge limiter for public deployments.
let windowStart = Date.now();
let attempts = 0;
export async function POST(request: Request) {
  if (!sameOrigin(request))
    return Response.json({ error: "Origin rejected" }, { status: 403 });
  if (Date.now() - windowStart > 60000) {
    windowStart = Date.now();
    attempts = 0;
  }
  if (++attempts > 20)
    return Response.json(
      { error: "Too many login attempts. Try again in a minute." },
      { status: 429 }
    );
  let raw: string;
  try {
    raw = await limitedText(request, 4096);
  } catch {
    return Response.json({ error: "Request too large" }, { status: 413 });
  }
  if (raw.length > 4096)
    return Response.json({ error: "Request too large" }, { status: 413 });
  let password: unknown;
  try {
    password = JSON.parse(raw).password;
  } catch {
    return Response.json({ error: "Invalid request" }, { status: 400 });
  }
  const expected = process.env.DASHBOARD_PASSWORD;
  if (!expected)
    return Response.json(
      { error: "Dashboard password is not configured" },
      { status: 503 }
    );
  if (typeof password !== "string" || !equal(password, expected))
    return Response.json({ error: "Incorrect password" }, { status: 401 });
  await setSession();
  return Response.json({ ok: true });
}
export async function DELETE(request: Request) {
  if (!sameOrigin(request)) return new Response(null, { status: 403 });
  await clearSession();
  return Response.json({ ok: true });
}
