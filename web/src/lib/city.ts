// The city that someone looks at, on every page that has more than one.
import { browserStorage } from "./storage";

const KEY = "seatgate-city";

export const rememberedCity = () => browserStorage.get(KEY) ?? "";

export const rememberCity = (city: string) => browserStorage.set(KEY, city);
