"use client";

import { createBrowserClient } from "@supabase/ssr";
import type { Database } from "../database.types";

let client: ReturnType<typeof createBrowserClient<Database>> | undefined;

/** Browser Supabase client (one per tab). Session comes from cookies set
 *  by the server; RLS applies to every query and Realtime subscription. */
export function getBrowserClient() {
  if (!client) {
    // Inlined at build time by Next.js.
    const url = process.env.NEXT_PUBLIC_SUPABASE_URL!;
    const key = process.env.NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY!;
    client = createBrowserClient<Database>(url, key);
  }
  return client;
}
