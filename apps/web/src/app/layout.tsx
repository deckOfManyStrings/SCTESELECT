import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "SCTE Monitor & Fixer",
  description: "Watch, filter and forward SCTE-35 cues on live SRT feeds.",
};

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html lang="en" className="h-full antialiased">
      <body className="min-h-full flex flex-col">{children}</body>
    </html>
  );
}
