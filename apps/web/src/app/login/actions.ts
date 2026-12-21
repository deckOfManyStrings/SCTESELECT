"use server";

import { headers } from "next/headers";
import { redirect } from "next/navigation";
import { createClient } from "@/lib/supabase/server";

export interface AuthState {
  error?: string;
  message?: string;
  email?: string;
}

/** Only same-site paths, so ?next= cannot send people elsewhere. */
function safeNext(v: FormDataEntryValue | null): string {
  const s = typeof v === "string" ? v : "";
  return s.startsWith("/") && !s.startsWith("//") ? s : "/feeds";
}

async function origin(): Promise<string> {
  const h = await headers();
  const o = h.get("origin");
  if (o) return o;
  const host = h.get("x-forwarded-host") ?? h.get("host") ?? "localhost:3000";
  const proto = h.get("x-forwarded-proto") ?? (host.startsWith("localhost") || host.startsWith("127.") ? "http" : "https");
  return `${proto}://${host}`;
}

function fields(form: FormData) {
  return {
    email: String(form.get("email") ?? "").trim(),
    password: String(form.get("password") ?? ""),
    next: safeNext(form.get("next")),
  };
}

export async function signIn(_: AuthState, form: FormData): Promise<AuthState> {
  const { email, password, next } = fields(form);
  if (!email || !password) return { error: "Enter your email and password.", email };
  const supabase = await createClient();
  const { error } = await supabase.auth.signInWithPassword({ email, password });
  if (error) {
    return {
      error: error.message === "Email not confirmed"
        ? "Confirm your email first: open the link we sent you."
        : "That email and password do not match.",
      email,
    };
  }
  redirect(next);
}

export async function signUp(_: AuthState, form: FormData): Promise<AuthState> {
  const { email, password } = fields(form);
  if (!email) return { error: "Enter your email.", email };
  if (password.length < 8) return { error: "Choose a password of at least 8 characters.", email };
  const supabase = await createClient();
  const { data, error } = await supabase.auth.signUp({
    email,
    password,
    options: { emailRedirectTo: `${await origin()}/auth/confirm?next=/welcome` },
  });
  if (error) return { error: error.message, email };
  if (!data.session) {
    return { message: `We sent a confirmation link to ${email}. Open it to finish signing up.`, email };
  }
  redirect("/welcome");
}

export async function sendMagicLink(_: AuthState, form: FormData): Promise<AuthState> {
  const { email, next } = fields(form);
  if (!email) return { error: "Enter your email to get a sign-in link." };
  const supabase = await createClient();
  const { error } = await supabase.auth.signInWithOtp({
    email,
    options: { emailRedirectTo: `${await origin()}/auth/confirm?next=${encodeURIComponent(next)}`, shouldCreateUser: true },
  });
  if (error) return { error: error.message, email };
  return { message: `Sign-in link sent to ${email}. It works once and expires in an hour.`, email };
}

export async function signOut(): Promise<void> {
  const supabase = await createClient();
  await supabase.auth.signOut();
  redirect("/login");
}

/** One action for the password form; the tab picks sign-in or sign-up. */
export async function passwordAuth(prev: AuthState, form: FormData): Promise<AuthState> {
  return form.get("mode") === "sign-up" ? signUp(prev, form) : signIn(prev, form);
}
