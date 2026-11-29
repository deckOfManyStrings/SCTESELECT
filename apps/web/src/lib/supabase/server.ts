import { createServerClient } from "@supabase/ssr";
import { cookies } from "next/headers";
import { connection } from "next/server";
import type { Database } from "../database.types";
import { supabaseEnv } from "./env";

/** Supabase client for Server Components, Server Actions and Route Handlers.
 *  Uses the signed-in user's session from cookies; RLS applies. */
export async function createClient() {
  // Per-request work: the auth client reads the clock, which must not
  // happen while Next.js prerenders a route's static shell.
  await connection();
  const cookieStore = await cookies();
  const { url, key } = supabaseEnv();
  return createServerClient<Database>(url, key, {
    cookies: {
      getAll() {
        return cookieStore.getAll();
      },
      setAll(toSet) {
        try {
          for (const { name, value, options } of toSet) cookieStore.set(name, value, options);
        } catch {
          // Called from a Server Component: cookies are read-only there.
          // proxy.ts refreshes the session, so this is safe to ignore.
        }
      },
    },
  });
}
