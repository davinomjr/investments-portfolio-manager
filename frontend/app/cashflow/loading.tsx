export default function Loading() {
  return (
    <main className="mx-auto flex min-h-screen max-w-7xl flex-col gap-8 px-6 py-10 md:px-10">
      <section className="flex flex-col gap-4">
        <div className="h-3 w-24 animate-pulse rounded-full bg-white/15" />
        <div className="h-12 w-3/4 animate-pulse rounded-2xl bg-white/10" />
      </section>

      <section className="rounded-[2rem] border border-white/15 bg-[#222530] p-6">
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          {Array.from({ length: 4 }).map((_, i) => (
            <div key={i} className="rounded-[1.75rem] border border-white/10 bg-[#272a36] p-5">
              <div className="h-3 w-20 animate-pulse rounded-full bg-white/10" />
              <div className="mt-3 h-8 w-28 animate-pulse rounded-xl bg-white/15" />
            </div>
          ))}
        </div>
      </section>
    </main>
  );
}
