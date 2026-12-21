import Link from "next/link";
import { Suspense } from "react";
import { Mark } from "@/components/mark";
import { requireSession } from "@/lib/data";
import { signOut } from "../login/actions";

/** The app shell: an icon rail on desktop, a bottom bar on a phone. */
export default function AppLayout({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex min-h-screen flex-col sm:flex-row">
      <nav
        aria-label="Main"
        className="fixed inset-x-0 bottom-0 z-20 flex h-14 items-center justify-around border-t border-border bg-ground sm:static sm:h-auto sm:w-[52px] sm:flex-col sm:justify-start sm:gap-2 sm:border-r sm:border-t-0 sm:py-4"
      >
        <Link href="/feeds" aria-label="SCTE Monitor home" className="hidden h-9 w-9 items-center justify-center sm:mb-4 sm:flex">
          <Mark size={22} />
        </Link>
        <RailLink href="/feeds" label="Feeds">
          <path d="M3 7h18M3 12h18M3 17h12" />
        </RailLink>
        <div className="hidden sm:block sm:flex-1" />
        <form action={signOut}>
          <button
            type="submit"
            title="Sign out"
            aria-label="Sign out"
            className="flex h-10 w-14 flex-col items-center justify-center gap-0.5 text-muted hover:text-ink sm:h-9 sm:w-9"
          >
            <Icon>
              <path d="M15 4h4v16h-4M10 8l-4 4 4 4M6 12h11" />
            </Icon>
            <span className="text-[10px] sm:hidden">Sign out</span>
          </button>
        </form>
      </nav>
      <div className="min-w-0 flex-1 pb-16 sm:pb-0">
        <Suspense fallback={<ShellFallback />}>
          <Scope />
        </Suspense>
        {children}
      </div>
    </div>
  );
}

function RailLink({ href, label, children }: { href: string; label: string; children: React.ReactNode }) {
  return (
    <Link
      href={href}
      title={label}
      aria-label={label}
      className="flex h-10 w-14 flex-col items-center justify-center gap-0.5 text-ink sm:h-9 sm:w-9 sm:shadow-[inset_-1px_0_0_var(--accent)]"
    >
      <Icon>{children}</Icon>
      <span className="text-[10px] sm:hidden">{label}</span>
    </Link>
  );
}

function Icon({ children }: { children: React.ReactNode }) {
  return (
    <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {children}
    </svg>
  );
}

/** Workspace and account line at the top of every app screen. */
async function Scope() {
  const s = await requireSession();
  const orgs = s.orgs.map((o) => o.name).join(", ");
  return (
    <div className="flex h-11 items-center justify-between gap-4 border-b border-border px-6 text-[12px] text-muted sm:px-8">
      <span className="truncate">
        <span className="font-semibold text-ink">{orgs}</span>
      </span>
      <span className="truncate">{s.email}</span>
    </div>
  );
}

function ShellFallback() {
  return <div className="h-11 border-b border-border" />;
}
