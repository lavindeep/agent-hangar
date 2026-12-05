import { Component, type ReactNode } from "react";

// Without this, one bad value from the program leaves a blank page with no way forward.
export class ErrorBoundary extends Component<{ children: ReactNode }, { message: string | null }> {
  state = { message: null };

  static getDerivedStateFromError(error: unknown) {
    return { message: error instanceof Error ? error.message : String(error) };
  }

  render() {
    if (this.state.message === null) return this.props.children;
    return (
      <main className="mx-auto max-w-xl px-6 py-24">
        <h1 className="text-2xl font-bold">The dashboard couldn't show this page</h1>
        <p className="mt-3">
          Your files and the library are unaffected. Reload the page. If it happens again, run{" "}
          <code className="font-mono">hangar status</code> in a terminal and report what the dashboard said:
        </p>
        <pre className="mt-4 overflow-x-auto font-mono text-sm">{this.state.message}</pre>
        <button type="button" className="mt-6 underline" onClick={() => window.location.reload()}>
          Reload
        </button>
      </main>
    );
  }
}
