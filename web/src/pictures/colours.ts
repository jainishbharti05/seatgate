// Which picture and which colour a show has. This is apart from the drawings,
// because the waiting page needs only the colour.
import type { CSSProperties } from "react";
import type { Category } from "../api/types";

/** All of them are dark enough for white text on top. */
const COLOURS = {
  train: "#7b4d88",
  lift: "#a14a20",
  lanterns: "#5a3d9a",
  umbrella: "#b82a5c",
  horn: "#0f6456",
  shoes: "#2f56c6",
  microphone: "#b2343c",
  lighthouse: "#1f6c88",
  mask: "#8d2450",
  basketball: "#28468f",
  greenhouse: "#2b6b4d",
  pool: "#255a9e",
  seat: "#4b3a8f",
  reel: "#2c5d63",
  note: "#94306f",
} as const;

export type PictureName = keyof typeof COLOURS;

const OF_CATEGORY: Record<Category, PictureName> = {
  movie: "reel",
  concert: "note",
  comedy: "microphone",
  theatre: "mask",
  sport: "basketball",
};

/** What the api says about the picture of a title or an event. */
export type Pictured = { artwork: string; category: Category };

/** The picture that the database names, or else the one of the category. */
export const pictureOf = ({ artwork, category }: Pictured): PictureName =>
  Object.hasOwn(COLOURS, artwork) ? (artwork as PictureName) : OF_CATEGORY[category];

export const colourOf = (show: Pictured): string => COLOURS[pictureOf(show)];

/** Attributes that give an element and all that is in it the colour of a show. */
export const inColourOf = (show: Pictured) => ({ "data-show-colour": "", style: { "--c": colourOf(show) } as CSSProperties });
