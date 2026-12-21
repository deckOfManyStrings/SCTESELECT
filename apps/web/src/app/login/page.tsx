import type { Metadata } from "next";
import { Suspense } from "react";
import { Mark } from "@/components/mark";
import { LoginForm } from "./login-form";

export const metadata: Metadata = { title: "Sign in" };

export default function LoginPage() {
  return (
    <main className="grid min-h-screen grid-cols-1 lg:grid-cols-[1fr_minmax(420px,40%)]">
      <section className="flex flex-col justify-between gap-12 px-8 py-10 lg:px-16 lg:py-16">
        <div className="flex items-center gap-2.5 text-[15px] font-semibold">
          <Mark size={24} />
          SCTE Monitor
        </div>
        <div className="max-w-[560px]">
          <h1 className="text-[26px] font-semibold leading-tight tracking-[-0.01em]">
            Every ad break on your live feeds, as it happens.
          </h1>
          <p className="mt-4 max-w-[480px] text-[15px] leading-relaxed text-muted">
            See each cue the moment your encoder sends it, check that breaks start and end on time, and
            spot damaged or missing cues before your partners do.
          </p>
          <SampleStrip />
        </div>
        <p className="text-[12px] text-muted">SRT in, SCTE-35 decoded, feed forwarded unchanged.</p>
      </section>
      <section className="flex items-center justify-center bg-surface px-8 py-16">
        <Suspense fallback={<div className="h-[340px] w-full max-w-[360px]" />}>
          <LoginForm />
        </Suspense>
      </section>
    </main>
  );
}

/** A small, static picture of the product's own timeline: three 60-second
 *  breaks inside a 10-minute program, as the test stream sends them. */
function SampleStrip() {
  const breaks = [60, 240, 420]; // seconds into the 10-minute loop
  return (
    <figure className="mt-10" aria-label="Example: three one-minute ad breaks in a ten-minute program">
      <svg viewBox="0 0 600 64" className="w-full max-w-[560px]" role="img" aria-hidden="true">
        <rect x="0" y="40" width="600" height="8" rx="2" fill="var(--program)" opacity="0.35" />
        {breaks.map((s) => (
          <rect key={s} x={s} y="14" width="60" height="20" rx="4" fill="var(--ad)" />
        ))}
        <rect x="599" y="6" width="1" height="50" fill="var(--accent)" />
      </svg>
      <figcaption className="mt-2 flex max-w-[560px] justify-between text-[12px] text-muted">
        <span>Ad breaks above, the program below</span>
        <span>now</span>
      </figcaption>
    </figure>
  );
}
