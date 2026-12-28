/** For the whole page. It uses none of our other components, because one of them could be the broken one. */
export function BrokenPage() {
  return (
    <>
      <header className="header"><a className="logo" href="/">SeatGate</a></header>
      <main className="page" role="alert">
        <h1>This page stopped working</h1>
        <p className="prose">
          Seats that you hold stay yours until their time runs out.{" "}
          <button type="button" className="link" onClick={() => location.reload()}>Reload the page</button>
        </p>
      </main>
    </>
  );
}
