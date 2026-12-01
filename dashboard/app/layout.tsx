import type { Metadata } from "next";
import "./globals.css";
export const metadata: Metadata = {
  title: "Switchboard · Gateway control",
  description:
    "Provider routing, request telemetry, and cost visibility for your LLM gateway.",
};
export default function RootLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="en">
      <body>{children}</body>
    </html>
  );
}
