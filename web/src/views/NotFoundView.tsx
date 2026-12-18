export function NotFoundView({ name }: { name: string }) {
  return (
    <section className="py-12 text-center">
      <h1 className="text-lg font-semibold">Not found</h1>
      <p className="text-muted-foreground">{name} was not found.</p>
    </section>
  );
}
