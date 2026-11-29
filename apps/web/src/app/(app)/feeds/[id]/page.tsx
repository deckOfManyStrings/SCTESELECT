import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { Suspense } from "react";
import { feedDetail } from "@/lib/data";
import { FeedMonitor } from "./feed-monitor";

export const metadata: Metadata = { title: "Feed" };

type Params = Promise<{ id: string }>;

export default function FeedPage({ params }: { params: Params }) {
  return (
    <Suspense fallback={<Loading />}>
      <Feed params={params} />
    </Suspense>
  );
}

async function Feed({ params }: { params: Params }) {
  const { id } = await params;
  if (!/^[0-9a-f-]{36}$/i.test(id)) notFound();
  const detail = await feedDetail(id);
  if (!detail) notFound();
  return <FeedMonitor initial={detail} />;
}

function Loading() {
  return (
    <div className="px-6 pt-6 sm:px-8" aria-busy="true">
      <div className="h-8 w-64 rounded-[6px] bg-raised" />
      <div className="mt-8 h-[160px] rounded-[6px] bg-surface" />
      <div className="mt-8 h-[240px] rounded-[6px] bg-surface" />
    </div>
  );
}
