import { useState, type ReactNode } from "react";
import type { Category } from "../api/types";

// Our own drawings, printed in one ink on the colour of the ticket. "cut" is
// where the paper shows through. A title names its drawing in the database.
const line = { fill: "none", stroke: "currentColor", strokeWidth: 5, strokeLinecap: "round", strokeLinejoin: "round" } as const;
const cutLine = { ...line, stroke: "var(--p)", strokeWidth: 3 } as const;

const FOOT = "M-10-6c-2-17 2-27 10-27s13 10 11 27c-1 8-4 12-10 12S-9 2-10-6zM-7 12H8v8q0 9-7.5 9T-7 20z";

// Where a drawing starts, how wide it is, and the drawing. All are 90 high.
const DRAWINGS: Record<string, [left: number, width: number, drawing: ReactNode]> = {
  train: [31, 58, (
    <>
      <path d="M35 68V26q0-15 25-15t25 15v42q0 4-4 4H39q-4 0-4-4z" />
      <path className="cut" d="M42 30h15v17H42zM63 30h15v17H63z" />
      <circle className="cut" cx="60" cy="59" r="5" />
      <path {...line} d="M46 74 34 87M74 74l12 13M40 82h40" />
    </>
  )],
  lift: [28, 64, (
    <>
      <path d="M28 5h64v80H28z" />
      <path className="cut" d="M36 21h48v64H36z" />
      <path {...cutLine} d="M53 14a7 6 0 0 1 14 0" />
      <circle cx="60" cy="41" r="8" />
      <path d="M50 37v-6q10-5 20 0v6zM44 85V66q0-14 16-14t16 14v19z" />
      <path {...cutLine} d="M60 58v20" strokeDasharray="0 7" />
    </>
  )],
  lanterns: [8, 105, (
    <>
      <path {...line} strokeWidth={2.5} d="M27 0v28M62 0v14M96 0v36" />
      <path d="M21 25h12v5H21zM55 11h14v5H55zM90 33h12v5H90z" />
      <ellipse cx="27" cy="47" rx="17" ry="19" />
      <ellipse cx="62" cy="37" rx="20" ry="23" />
      <ellipse cx="96" cy="53" rx="15" ry="17" />
      <path {...cutLine} strokeWidth={2} d="M13 41q14 5 28 0M12 52q15 5 30 0M46 28q16 6 32 0M43 38q19 6 38 0M46 48q16 6 32 0M83 48q13 5 26 0M83 58q13 5 26 0" />
      <path {...line} strokeWidth={2.5} d="M27 66v9M62 60v14M96 70v9" />
    </>
  )],
  umbrella: [13, 94, (
    <>
      <path d="M14 48C16 24 36 11 60 11s44 13 46 37q-8-8-15.5 0-7.5-8-15 0-7.5-8-15.5 0-7.5-8-15 0-7.5-8-15.5 0-8-8-15.5 0z" />
      <path {...line} d="M60 6v64q0 10 8 10t8-8" />
      <path {...line} strokeWidth={3} d="M24 60l-4 11M40 64l-4 11M95 60l-4 11M22 80l-2 5M100 78l-2 6" />
    </>
  )],
  horn: [6, 98, (
    <>
      <path d="M12 35h62q15-2 32-22v54Q89 47 74 45H12z" />
      <path d="M6 32h7v16H6zM38 16h7v22h-7zM51 16h7v22h-7zM64 16h7v22h-7zM35 11h13v6H35zM48 11h13v6H48zM61 11h13v6H61z" />
      <path {...line} d="M30 44v18q0 12 12 12h26q12 0 12-12V46" />
    </>
  )],
  shoes: [18, 84, (
    <>
      <path d={FOOT} transform="translate(38 44) rotate(-14) scale(1.15)" />
      <path d={FOOT} transform="translate(82 50) rotate(-14) scale(1.15)" />
    </>
  )],
  microphone: [33, 54, (
    <>
      <rect x="46" y="4" width="28" height="48" rx="14" />
      <path {...cutLine} strokeWidth={2.5} d="M46 20h10M46 28h10M46 36h10M64 20h10M64 28h10M64 36h10" />
      <path {...line} d="M36 34v5q0 24 24 24t24-24v-5M60 64v19M42 85h36" />
    </>
  )],
  lighthouse: [3, 113, (
    <>
      <path d="M47 82l6-46h14l6 46z" />
      <path className="cut" d="M52 46h16l1.5 10h-19zM49.5 66h21l1 9h-23z" />
      <path d="M48 32h24v5H48zM52 18h16v14H52zM49 18 60 8l11 10z" />
      <path d="M48 24 8 10v28zM72 24l40-14v28z" />
      <path className="cut" d="M56 21h8v8h-8z" />
      <path {...line} strokeWidth={4} d="M6 85q7-6 14 0t14 0 14 0 14 0 14 0 14 0 14 0 10-2" />
    </>
  )],
  mask: [24, 72, (
    <>
      <path d="M24 10q36 12 72 0v32q0 32-36 44-36-12-36-44z" />
      <path className="cut" d="M36 36q9-12 19 0-10 7-19 0zM65 36q10-12 19 0-9 7-19 0zM40 55q20 13 40 0-3 20-20 20T40 55z" />
    </>
  )],
  basketball: [22, 76, (
    <>
      <circle cx="60" cy="45" r="38" />
      <path {...cutLine} d="M22 45h76M60 7v76M33 18q20 27 0 54M87 18q-20 27 0 54" />
    </>
  )],
  greenhouse: [14, 92, (
    <>
      <path d="M14 85V38L60 5l46 33v47z" />
      <path className="cut" d="M21 79V42l16-11.500V79zM42 79V27l15.5-11v63zM62.5 79V16L78 27v52zM83 79V30.500L99 42v37z" />
      <path d="M29 79q-9-14 0-28 9 14 0 28zM50 79q-9-22 0-40 9 18 0 40zM70 79q-9-17 0-32 9 15 0 32zM91 79q-8-11 0-22 8 11 0 22z" />
    </>
  )],
  pool: [5, 111, (
    <>
      <path d="M36 8a19 19 0 1 0 19 25A16 16 0 0 1 36 8z" />
      <path {...line} d="M70 68V22q0-11 9-11t9 11M94 68V22q0-11 9-11t9 11M70 38h24M70 53h24" />
      <path {...line} d="M8 70q9-8 17.5 0t17.5 0 17.5 0 17.5 0 17.5 0 17.5 0M8 84q9-8 17.5 0t17.5 0 17.5 0 17.5 0 17.5 0 17.5 0" />
    </>
  )],
  seat: [16, 88, (
    <>
      <path d="M32 50V16q0-10 10-10h36q10 0 10 10v34z" />
      <path {...cutLine} d="M46 18v22M60 18v22M74 18v22" />
      <path d="M30 54h60v14q0 4-4 4H34q-4 0-4-4zM16 38h11v36H16zM93 38h11v36H93zM36 74h8v12h-8zM76 74h8v12h-8z" />
    </>
  )],
  reel: [19, 92, (
    <>
      <circle cx="56" cy="43" r="37" />
      <g className="cut">
        <circle cx="56" cy="22" r="8.5" />
        <circle cx="76" cy="36.5" r="8.5" />
        <circle cx="68.3" cy="60" r="8.5" />
        <circle cx="43.7" cy="60" r="8.5" />
        <circle cx="36" cy="36.5" r="8.5" />
        <circle cx="56" cy="43" r="3" />
      </g>
      <path {...line} d="M58 83h50" />
    </>
  )],
  note: [19, 76, (
    <>
      <path d="M42 14 92 4v14L42 28z" />
      <path {...line} d="M44.5 18v50M89.5 8v50" />
      <ellipse cx="34" cy="70" rx="14" ry="11" transform="rotate(-18 34 70)" />
      <ellipse cx="79" cy="60" rx="14" ry="11" transform="rotate(-18 79 60)" />
    </>
  )],
};

const DEFAULTS: Record<Category, string> = {
  movie: "reel",
  concert: "note",
  comedy: "microphone",
  theatre: "mask",
  sport: "basketball",
};

type Pictured = { artwork: string; category: Category; poster_url: string };

/** The poster of an imported film, or else our own drawing. */
export function Artwork({ of }: { of: Pictured }) {
  const [broken, setBroken] = useState(false);
  if (of.poster_url && !broken) {
    // The name of the film is right next to it, so there is nothing to add for
    // people who can't see it.
    return <img className="film-poster" src={of.poster_url} alt="" width={342} height={513} loading="lazy" onError={() => setBroken(true)} />;
  }
  const [left, width, drawing] = DRAWINGS[of.artwork] ?? DRAWINGS[DEFAULTS[of.category]]!;
  return (
    <svg className="artwork" viewBox={`${left} 0 ${width} 90`} fill="currentColor" aria-hidden="true">{drawing}</svg>
  );
}
