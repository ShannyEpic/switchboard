export async function gateway(
  path: string,
  admin = true,
  init: RequestInit = {}
) {
  const base = process.env.GATEWAY_URL || "http://localhost:8080";
  const key = admin ? process.env.ADMIN_API_KEY : process.env.GATEWAY_API_KEY;
  if (!key) throw new Error("Gateway credentials are not configured");
  return fetch(`${base}${path}`, {
    ...init,
    cache: "no-store",
    signal: AbortSignal.timeout(35000),
    headers: { ...init.headers, Authorization: `Bearer ${key}` },
  });
}
