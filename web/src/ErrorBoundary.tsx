import { Component, type ReactNode } from "react";

/**
 * Shows something else when what is inside can't be drawn, because of a bug or
 * because code that loads later is gone after an update. Without it, React
 * removes the whole page. React has this only for classes.
 */
export class ErrorBoundary extends Component<{ fallback: ReactNode; children: ReactNode }, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  override render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}

/** For the whole page. It uses none of our other components, because one of them could be the broken one. */
export function BrokenPage() {
  return (
    <>
      <header className="bar"><a className="wordmark" href="/">SeatGate</a></header>
      <main className="page" role="alert">
        <h1>This page stopped working</h1>
        <p className="lead">
          Seats that you hold stay yours until their time runs out.{" "}
          <button type="button" className="link" onClick={() => location.reload()}>Reload the page</button>
        </p>
      </main>
    </>
  );
}
