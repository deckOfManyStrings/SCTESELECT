import Link from "next/link";

export default function FeedNotFound() {
  return (
    <div className="px-6 pt-6 sm:px-8">
      <h1 className="text-[26px] font-semibold leading-tight tracking-[-0.01em]">Feed not found</h1>
      <p className="mt-2 max-w-[520px] text-muted">
        This feed does not exist, or it belongs to a workspace you are not a member of.
      </p>
      <Link href="/feeds" className="mt-6 inline-block text-ink underline underline-offset-4">
        Back to your feeds
      </Link>
    </div>
  );
}
