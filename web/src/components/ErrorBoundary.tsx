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
