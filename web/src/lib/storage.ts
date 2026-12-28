// What the browser remembers. Some browsers forbid storage, or it is full, and
// then everything still has to work, only without the memory.

function safely(storage: () => Storage) {
  return {
    get(key: string): string | undefined {
      try {
        return storage().getItem(key) ?? undefined;
      } catch {
        return undefined;
      }
    },
    /** What someone else could have changed is not to be trusted, so the caller checks its shape. */
    getJson(key: string): unknown {
      try {
        return JSON.parse(storage().getItem(key) ?? "null");
      } catch {
        return null;
      }
    },
    set(key: string, value: string) {
      try {
        storage().setItem(key, value);
      } catch {
        // Then it lasts until the page is left.
      }
    },
    remove(key: string) {
      try {
        storage().removeItem(key);
      } catch {
        // There is nothing to remove.
      }
    },
  };
}

/** Shared by all tabs, and kept after the browser is closed. */
export const browserStorage = safely(() => localStorage);

/** Only for this tab. It survives a reload. */
export const tabStorage = safely(() => sessionStorage);
