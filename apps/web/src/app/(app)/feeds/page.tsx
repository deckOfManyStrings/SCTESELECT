import type { Metadata } from "next";
import { Suspense } from "react";
import { feedOverview } from "@/lib/data";
import { FeedsLive } from "./feeds-live";

export const metadata: Metadata = { title: "Feeds" };

export default function FeedsPage() {
  return (
    <main className="px-6 pb-16 pt-6 sm:px-8">
      <h1 className="text-[26px] font-semibold leading-tight tracking-[-0.01em]">Feeds</h1>
      <p className="mt-1 text-muted">Open a feed to watch its cues and ad breaks live.</p>
      <Suspense fallback={<div className="mt-6 h-[96px] rounded-[6px] bg-surface" aria-busy="true" />}>
        <List />
      </Suspense>
    </main>
  );
}

async function List() {
  return <FeedsLive initial={await feedOverview()} />;
}
