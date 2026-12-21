// Finishes email links: magic-link sign-in, sign-up confirmation and
// (later) invitations. Supabase sends either a PKCE `code` or a
// `token_hash` + `type`, depending on the email template.

import type { EmailOtpType } from "@supabase/supabase-js";
import { NextResponse, type NextRequest } from "next/server";
import { createClient } from "@/lib/supabase/server";

export async function GET(request: NextRequest) {
  const url = request.nextUrl;
  const nextParam = url.searchParams.get("next") ?? "/feeds";
  const next = nextParam.startsWith("/") && !nextParam.startsWith("//") ? nextParam : "/feeds";
  const supabase = await createClient();

  const code = url.searchParams.get("code");
  const tokenHash = url.searchParams.get("token_hash");
  const type = url.searchParams.get("type") as EmailOtpType | null;

  let error: string | null = "This link is incomplete.";
  if (code) {
    ({ error } = await supabase.auth.exchangeCodeForSession(code).then((r) => ({ error: r.error?.message ?? null })));
  } else if (tokenHash && type) {
    ({ error } = await supabase.auth.verifyOtp({ token_hash: tokenHash, type }).then((r) => ({ error: r.error?.message ?? null })));
  }

  const dest = url.clone();
  dest.search = "";
  if (error) {
    dest.pathname = "/login";
    dest.searchParams.set("message", "That sign-in link has expired or was already used. Ask for a new one.");
  } else {
    const [path, query] = next.split("?");
    dest.pathname = path;
    if (query) dest.search = `?${query}`;
  }
  return NextResponse.redirect(dest);
}
