import { limitedText } from "@/lib/body";
import { authenticated, sameOrigin } from "@/lib/auth";
import { gateway } from "@/lib/gateway";
export async function POST(request: Request) {
  if (!sameOrigin(request)) return new Response(null, { status: 403 });
  if (!(await authenticated()))
    return Response.json({ error: "Sign in first" }, { status: 401 });
  let body: string;
  try {
    body = await limitedText(request, 65536);
  } catch {
    return Response.json({ error: "Request too large" }, { status: 413 });
  }
  if (body.length > 65536)
    return Response.json({ error: "Prompt is too large" }, { status: 413 });
  try {
    const response = await gateway("/v1/chat/completions", false, {
      method: "POST",
      body,
      headers: {
        "Content-Type": "application/json",
        "X-Switchboard-Cache":
          request.headers.get("X-Switchboard-Cache") === "true"
            ? "true"
            : "false",
      },
    });
    return new Response(response.body, {
      status: response.status,
      headers: {
        "Content-Type":
          response.headers.get("Content-Type") || "application/json",
        "Cache-Control": "no-store",
        "X-Switchboard-Cache":
          response.headers.get("X-Switchboard-Cache") || "BYPASS",
        "X-Switchboard-Provider":
          response.headers.get("X-Switchboard-Provider") || "unknown",
      },
    });
  } catch {
    return Response.json(
      { error: { message: "Gateway unreachable or request timed out" } },
      { status: 503 }
    );
  }
}
