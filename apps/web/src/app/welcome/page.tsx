import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { Suspense } from "react";
import { Mark } from "@/components/mark";
import { requireSession } from "@/lib/data";
import { WelcomeForm } from "./welcome-form";

export const metadata: Metadata = { title: "Welcome" };

export default function WelcomePage() {
  return (
    <main className="flex min-h-screen items-center justify-center px-8 py-16">
      <div className="w-full max-w-[420px]">
        <div className="mb-10 flex items-center gap-2.5 text-[15px] font-semibold">
          <Mark size={24} />
          SCTE Monitor
        </div>
        <h1 className="text-[26px] font-semibold leading-tight tracking-[-0.01em]">Name your workspace</h1>
        <p className="mt-3 text-[15px] leading-relaxed text-muted">
          Usually your company or station. Feeds, agents and teammates live inside it, and only its members
          can see them.
        </p>
        <Suspense fallback={<div className="mt-8 h-[120px]" />}>
          <Gate />
        </Suspense>
      </div>
    </main>
  );
}

async function Gate() {
  const session = await requireSession({ allowNoOrg: true });
  if (session.orgs.length > 0) redirect("/feeds");
  return <WelcomeForm email={session.email} />;
}
