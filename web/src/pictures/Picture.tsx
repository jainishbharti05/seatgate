import { useEffect, useRef, useState, type RefObject } from "react";
import { pictureOf, type Pictured, type PictureName } from "./colours";
import styles from "./Picture.module.css";
import { mountSeatPicture, type PictureOptions } from "./seatPicture";

type Props = Omit<PictureOptions, "hole" | "seatSize"> & {
  of: Pictured & { poster_url: string };
  /** Gives the picture its shape. */
  className?: string;
  seatSize?: number;
  hole?: RefObject<HTMLElement | null>;
};

/**
 * The poster of an imported film, or else our own picture made of seats. The
 * name of the show is always next to it, so there is nothing to add for people
 * who can't see it.
 */
export function Picture({ of, className, ...options }: Props) {
  const [broken, setBroken] = useState(false);
  if (of.poster_url && !broken) {
    // Always whole and in its own colours, because it is someone else's work.
    return (
      <span className={`${styles.poster} ${className}`}>
        <img src={of.poster_url} alt="" width={342} height={513} loading="lazy" onError={() => setBroken(true)} />
      </span>
    );
  }
  return <SeatPicture name={pictureOf(of)} className={className} {...options} />;
}

function SeatPicture({ name, className, seatSize = 7.6, align, faceDown, entrance, lively, hole }: Omit<Props, "of"> & { name: PictureName }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  useEffect(
    () => mountSeatPicture(canvas.current!, name, { seatSize, align, faceDown, entrance, lively, hole: hole?.current }),
    [name, seatSize, align, faceDown, entrance, lively, hole],
  );
  return <canvas ref={canvas} className={`${styles.seats} ${className}`} aria-hidden="true" />;
}
