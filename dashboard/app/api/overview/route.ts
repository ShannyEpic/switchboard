import { authenticated } from "@/lib/auth";
import { gateway } from "@/lib/gateway";
export async function GET() {
  if (!(await authenticated()))
    return Response.json(
      { error: "Sign in to view telemetry" },
      { status: 401 }
    );
  try {
    const response = await gateway("/admin/overview");
    if (!response.ok) throw new Error();
    return Response.json(await response.json(), {
      headers: { "Cache-Control": "no-store" },
    });
  } catch {
    return Response.json(
      {
        error:
          "Gateway analytics are unavailable. Check gateway and PostgreSQL health.",
      },
      { status: 503 }
    );
  }
}
