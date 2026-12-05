import { Component, type ReactNode } from "react";
import { TriangleAlert } from "lucide-react";
import { Button, Direction } from "./ui";

// Without this, one bad value from the program leaves a blank page with no way forward.
export class ErrorBoundary extends Component<{ children: ReactNode }, { message: string | null }> {
  state = { message: null };

  static getDerivedStateFromError(error: unknown) {
    return { message: error instanceof Error ? error.message : String(error) };
  }

  render() {
    if (this.state.message === null) return this.props.children;
    return (
      <main>
        <Direction level="h1" icon={TriangleAlert} title="The dashboard couldn't show this page">
          <p className="text-fg">
            Your files and the library are unaffected. Reload the page. If it happens again, run{" "}
            <code className="font-mono">hangar status</code> in a terminal and report what the dashboard said:
          </p>
          <pre className="overflow-x-auto rounded-md bg-hover px-3.5 py-2.5 text-left font-mono text-sm">{this.state.message}</pre>
          <Button onClick={() => window.location.reload()}>Reload</Button>
        </Direction>
      </main>
    );
  }
}
