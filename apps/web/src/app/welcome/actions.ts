"use server";

import { redirect } from "next/navigation";
import { createClient } from "@/lib/supabase/server";

export interface WelcomeState {
  error?: string;
}

export async function createWorkspace(_: WelcomeState, form: FormData): Promise<WelcomeState> {
  const name = String(form.get("name") ?? "").trim();
  if (!name) return { error: "Give your workspace a name." };
  if (name.length > 200) return { error: "Keep the name under 200 characters." };
  const supabase = await createClient();
  const { error } = await supabase.rpc("create_organization", { p_name: name });
  if (error) return { error: "Could not create the workspace. Try again in a moment." };
  redirect("/feeds");
}
