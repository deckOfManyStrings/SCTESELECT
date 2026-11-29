/** Public Supabase settings. Only the publishable key belongs in the web
 *  app; the service role key never does (CLAUDE.md rule 6). */
export function supabaseEnv(): { url: string; key: string } {
  const url = process.env.NEXT_PUBLIC_SUPABASE_URL;
  const key = process.env.NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY;
  if (!url || !key) {
    throw new Error(
      "NEXT_PUBLIC_SUPABASE_URL and NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY must be set (apps/web/.env.local locally, Vercel env in production)",
    );
  }
  return { url, key };
}
