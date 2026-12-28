// The same crowd, but the sale opens 30 seconds after the event was created and
// then lets in 1,500 people a minute. Everyone waits in the lobby and in line.
// api/cmd/loadtest sets these numbers when it creates the event.
export { default, handleSummary, options } from "./shopper.js";
