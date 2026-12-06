import { createFileRoute } from "@tanstack/react-router";

/** Placeholder home route; slice 6 replaces it with the app shell. */
export const Route = createFileRoute("/")({
  /** Renders the placeholder page. */
  component: () => (
    <main className="p-6">
      <h1 className="text-xl font-semibold">Signalbox</h1>
    </main>
  ),
});
