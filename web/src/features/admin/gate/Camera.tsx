import jsQR from "jsqr";
import { useEffect, useRef, useState } from "react";
import styles from "./Camera.module.css";

const PAUSE_MS = 80;
// Enough for a code that fills a sixth of the picture, and quick on old phones.
const LONGEST_SIDE = 640;

/**
 * Shows the camera and reads QR codes. onFrame gets what each picture says, or
 * undefined if there is no code in it. Some browsers have a reader of their own,
 * but Safari and Firefox don't, so all of them use the same library.
 */
export function Camera({ onFrame }: { onFrame: (text: string | undefined) => void }) {
  const [state, setState] = useState<"off" | "starting" | "on">("off");
  const [problem, setProblem] = useState("");
  const [mirrored, setMirrored] = useState(false);
  const video = useRef<HTMLVideoElement>(null);
  const report = useRef(onFrame);
  useEffect(() => void (report.current = onFrame));

  const wanted = state !== "off";
  useEffect(() => {
    if (!wanted) return;
    let stopped = false;
    let stream: MediaStream | undefined;
    let timer: ReturnType<typeof setTimeout>;
    const canvas = document.createElement("canvas");
    const context = canvas.getContext("2d", { willReadFrequently: true })!;

    function read() {
      const { videoWidth, videoHeight } = video.current!;
      const scale = Math.min(1, LONGEST_SIDE / Math.max(videoWidth, videoHeight));
      const width = Math.round(videoWidth * scale);
      const height = Math.round(videoHeight * scale);
      if (width > 0 && height > 0) {
        if (canvas.width !== width || canvas.height !== height) Object.assign(canvas, { width, height });
        context.drawImage(video.current!, 0, 0, width, height);
        // Our codes are always black on white, so it needn't look for the opposite.
        const code = jsQR(context.getImageData(0, 0, width, height).data, width, height, { inversionAttempts: "dontInvert" });
        report.current(code?.data || undefined);
      }
      timer = setTimeout(read, PAUSE_MS);
    }

    function fail(message: string) {
      if (stopped) return;
      setProblem(message);
      setState("off");
    }

    async function start() {
      // Phones have one on the back. Computers ignore the wish.
      stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: { ideal: "environment" } } });
      const track = stream.getVideoTracks()[0]!;
      if (stopped) return track.stop();
      track.onended = () => fail("The camera stopped. Start it again, or type the code.");
      // People expect a camera that faces them to work like a mirror.
      setMirrored(track.getSettings().facingMode !== "environment");
      video.current!.srcObject = stream;
      await video.current!.play();
      if (stopped) return;
      setState("on");
      read();
    }
    start().catch((error) => fail(whyNot(error)));

    return () => {
      stopped = true;
      clearTimeout(timer);
      stream?.getTracks().forEach((track) => track.stop());
    };
  }, [wanted]);

  function turnOn() {
    // Browsers hide the camera from pages that don't come over HTTPS.
    if (!navigator.mediaDevices) {
      return setProblem("Browsers allow the camera only on HTTPS and on localhost. Type the code instead.");
    }
    setProblem("");
    setState("starting");
  }

  return (
    <div>
      <div className={styles.view}>
        {wanted ? (
          <video ref={video} className={mirrored ? styles.mirrored : undefined} muted playsInline aria-label="Camera" />
        ) : (
          <button type="button" className="button" onClick={turnOn}>Start the camera</button>
        )}
      </div>
      {problem && <p className="error" role="alert">{problem}</p>}
      {wanted && <button type="button" className="link" onClick={() => setState("off")}>Stop the camera</button>}
    </div>
  );
}

function whyNot(error: unknown): string {
  switch (error instanceof DOMException ? error.name : "") {
    case "NotAllowedError":
      return "The camera is blocked. Allow it for this page in your browser, or type the code.";
    case "NotFoundError":
      return "This device has no camera. Type the code instead.";
    case "NotReadableError":
      return "The camera can't be opened. Close other apps that use it, or type the code.";
    default:
      return "The camera didn't start. Try again, or type the code.";
  }
}
