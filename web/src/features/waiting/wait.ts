// The waiting page. It is one small file without React that never asks for the
// seat map, because thousands of people can have it open. Its only request to
// the api is the one for the place in line.
import "@fontsource-variable/onest/wght.css";
import "../../styles/base.css";
import "./wait.css";
import { forgetTicket, waitForAdmission, type Place } from "./admission";
import type { ApiError } from "../../api/http";
import { serverNow } from "../../api/serverClock";
import { api } from "../../api/shop";
import { paths } from "../../lib/paths";
import { count } from "../../lib/text";
import { dateTime } from "../../lib/time";
import { colourOf } from "../../pictures/colours";
import { onThemeChange, switchTheme, themeSwitchName } from "../../theme/theme";
import { showCrowd } from "./crowd";
import { forgetErrand, readErrand, saveErrand } from "./errand";

const eventId = location.pathname.split("/")[2] ?? "";
const errand = readErrand(eventId);

function show(name: string, text: string) {
  const element = document.getElementById(name)!;
  // Only real changes, so a screen reader doesn't repeat the page every poll.
  if (element.textContent !== text) element.textContent = text;
  element.hidden = text === "";
}

// Without a history entry for this page, "back" doesn't lead into the line.
const goToEvent = () => location.replace(paths.event(eventId));

function showPlace(place: Place) {
  const { position, queueLength } = place;
  const ahead = (position ?? 1) - 1;
  document.title = position ? `Number ${position} in line | SeatGate` : "Waiting room | SeatGate";
  show("number", ahead > 0 ? ahead.toLocaleString() : "");
  show("title", !position ? "Joining the line…" : ahead === 0 ? "You are next in line" : `${ahead === 1 ? "person is" : "people are"} ahead of you`);
  if (position) showCrowd({ ahead, behind: Math.max(0, (queueLength ?? position) - position) });
  show("wait", waitText(place));
  show("behind", behindText(place));
}

function waitText({ position, estimatedWaitSeconds: seconds, reconnecting }: Place): string {
  if (reconnecting) return position ? "Reconnecting. Your place is saved." : "The waiting room isn't answering. Trying again…";
  if (seconds !== undefined) {
    return seconds < 60 ? "Less than a minute to go." : `About ${count(Math.ceil(seconds / 60), "minute")} to go.`;
  }
  if (errand && Date.parse(errand.saleStartsAt) > serverNow()) {
    return `The sale opens ${dateTime(errand.saleStartsAt)}. Places are drawn at random until then, so yours can still change.`;
  }
  return "Nobody is being let in right now.";
}

function behindText({ position, queueLength }: Place): string {
  const behind = position && queueLength ? queueLength - position : 0;
  return behind > 0 ? `${count(behind, "person", "people")} behind you.` : "";
}

const left = new AbortController();
const leave = document.getElementById("leave") as HTMLButtonElement;
leave.addEventListener("click", async () => {
  leave.disabled = true;
  left.abort();
  // Nobody has to wait for a server that doesn't answer. It drops the place
  // once nobody asks for it.
  const answered = api.leaveQueue(eventId).catch(() => {});
  await Promise.race([answered, new Promise((resolve) => setTimeout(resolve, 2000))]);
  forgetTicket(eventId);
  goToEvent();
});

const theme = document.getElementById("theme")!;
const nameTheme = () => {
  theme.title = themeSwitchName();
  theme.ariaLabel = theme.title;
};
theme.addEventListener("click", switchTheme);
onThemeChange(nameTheme);
nameTheme();

if (errand) {
  const main = document.querySelector("main")!;
  main.dataset.showColour = "";
  main.style.setProperty("--c", colourOf(errand));
  show("event", errand.eventName);
  if (errand.seatIds.length > 0) {
    show("seats", `We hold the ${count(errand.seatIds.length, "seat")} you chose as soon as it's your turn, unless someone else takes them first.`);
  }
}

waitForAdmission(eventId, showPlace, left.signal).then(
  () => {
    if (errand) saveErrand(eventId, { ...errand, admitted: true });
    goToEvent();
  },
  (error: ApiError) => {
    if (left.signal.aborted) return;
    if (error.code === "unauthenticated") return goToEvent(); // it asks for the email
    forgetErrand(eventId);
    document.title = "Waiting room | SeatGate";
    show("title", "You are not in line");
    show("wait", error.message);
    for (const name of ["number", "behind", "seats", "keep-open"]) show(name, "");
    document.getElementById("crowd")!.hidden = true;
    leave.textContent = "Back to the event";
  },
);
