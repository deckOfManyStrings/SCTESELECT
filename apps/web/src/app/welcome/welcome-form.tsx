"use client";

import { useActionState } from "react";
import { createWorkspace, type WelcomeState } from "./actions";

export function WelcomeForm({ email }: { email: string }) {
  const [state, action, pending] = useActionState<WelcomeState, FormData>(createWorkspace, {});
  return (
    <form action={action} className="mt-8 flex flex-col gap-4">
      <label htmlFor="ws-name" className="flex flex-col gap-1.5">
        <span className="text-[12px] text-muted">Workspace name</span>
        <input
          id="ws-name"
          name="name"
          required
          maxLength={200}
          autoFocus
          placeholder="e.g. Northside Broadcasting"
          className="h-[34px] rounded-[6px] border border-control bg-surface px-3 text-[13px] text-ink outline-none placeholder:text-muted focus:border-accent"
        />
      </label>
      <button
        type="submit"
        disabled={pending}
        className="h-[34px] self-start rounded-full bg-ink px-5 text-[13px] font-semibold text-ground hover:opacity-90 disabled:opacity-60"
      >
        {pending ? "Creating…" : "Create workspace"}
      </button>
      <p aria-live="polite" className="min-h-5 text-[13px] text-negative">
        {state.error}
      </p>
      <p className="text-[12px] text-muted">Signed in as {email}. You will be its admin.</p>
    </form>
  );
}
