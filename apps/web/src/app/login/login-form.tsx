"use client";

import { useActionState, useState } from "react";
import { useSearchParams } from "next/navigation";
import { passwordAuth, sendMagicLink, type AuthState } from "./actions";

type Mode = "sign-in" | "sign-up";

export function LoginForm() {
  const params = useSearchParams();
  const next = params.get("next") ?? "/feeds";
  const notice = params.get("message");
  const [mode, setMode] = useState<Mode>("sign-in");
  const [pwState, pwAction, pwPending] = useActionState<AuthState, FormData>(passwordAuth, {});
  const [linkState, linkAction, linkPending] = useActionState<AuthState, FormData>(sendMagicLink, {});
  const [email, setEmail] = useState("");

  const message = linkState.message ?? pwState.message ?? notice;
  const error = linkState.error ?? pwState.error;

  return (
    <div className="w-full max-w-[360px]">
      <div role="tablist" aria-label="Account" className="mb-6 flex gap-6 border-b border-border">
        {(["sign-in", "sign-up"] as const).map((m) => (
          <button
            key={m}
            role="tab"
            type="button"
            aria-selected={mode === m}
            onClick={() => setMode(m)}
            className={`-mb-px pb-2 text-[13px] ${mode === m ? "text-ink selected-line" : "text-muted hover:text-ink"}`}
          >
            {m === "sign-in" ? "Sign in" : "Create account"}
          </button>
        ))}
      </div>

      <form action={pwAction} className="flex flex-col gap-4">
        <input type="hidden" name="next" value={next} />
        <input type="hidden" name="mode" value={mode} />
        <Field label="Email" name="email" type="email" autoComplete="email" value={email} onChange={setEmail} />
        <Field
          label="Password"
          name="password"
          type="password"
          autoComplete={mode === "sign-in" ? "current-password" : "new-password"}
          hint={mode === "sign-up" ? "At least 8 characters." : undefined}
        />
        <button
          type="submit"
          disabled={pwPending}
          className="h-[34px] rounded-full bg-ink px-4 text-[13px] font-semibold text-ground hover:opacity-90 disabled:opacity-60"
        >
          {pwPending ? "Working…" : mode === "sign-in" ? "Sign in" : "Create account"}
        </button>
      </form>

      <form action={linkAction} className="mt-5">
        <input type="hidden" name="next" value={next} />
        <input type="hidden" name="email" value={email} />
        <button
          type="submit"
          disabled={linkPending}
          className="h-[34px] w-full rounded-full border border-control px-4 text-[13px] text-ink hover:bg-raised disabled:opacity-60"
        >
          {linkPending ? "Sending…" : "Email me a sign-in link instead"}
        </button>
      </form>

      <div aria-live="polite" className="mt-5 min-h-10 text-[13px]">
        {error && <p className="text-negative">{error}</p>}
        {!error && message && <p className="text-ink">{message}</p>}
      </div>
    </div>
  );
}

function Field(props: {
  label: string;
  name: string;
  type: string;
  autoComplete: string;
  hint?: string;
  value?: string;
  onChange?: (v: string) => void;
}) {
  const id = `f-${props.name}`;
  return (
    <label htmlFor={id} className="flex flex-col gap-1.5">
      <span className="text-[12px] text-muted">{props.label}</span>
      <input
        id={id}
        name={props.name}
        type={props.type}
        required
        autoComplete={props.autoComplete}
        aria-describedby={props.hint ? `${id}-hint` : undefined}
        value={props.value}
        onChange={props.onChange ? (e) => props.onChange!(e.target.value) : undefined}
        className="h-[34px] rounded-[6px] border border-control bg-surface px-3 text-[13px] text-ink outline-none focus:border-accent"
      />
      {props.hint && (
        <span id={`${id}-hint`} className="text-[12px] text-muted">
          {props.hint}
        </span>
      )}
    </label>
  );
}
