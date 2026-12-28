import { paths } from "../lib/paths";
import styles from "./Search.module.css";

type Props = {
  value?: string;
  /** Missing outside the home page, where searching opens the home page instead. */
  onChange?: (query: string) => void;
};

/** Finds shows by name or venue. The home page reads the same "q" from its address. */
export function Search({ value, onChange }: Props) {
  return (
    <form role="search" className={styles.form} action={paths.home} onSubmit={onChange && ((e) => e.preventDefault())}>
      <label>
        <span className="visually-hidden">Search shows and venues</span>
        <input
          type="search"
          name="q"
          className="search"
          placeholder="Search shows and venues"
          autoComplete="off"
          value={value}
          onChange={onChange && ((e) => onChange(e.target.value))}
        />
      </label>
    </form>
  );
}
