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
