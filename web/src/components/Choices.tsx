import styles from "./Choices.module.css";

/** A row of words of which one is chosen, for a list that can be shown in a few ways. */
export function Choices<T extends string>({ label, choices, value, onChoose }: {
  /** Says what is chosen, for people who can't see it. */
  label: string;
  choices: readonly (readonly [value: T, name: string])[];
  value: T;
  onChoose: (value: T) => void;
}) {
  return (
    <div className={styles.choices} role="group" aria-label={label}>
      {choices.map(([choice, name]) => (
        <button key={choice} type="button" aria-pressed={choice === value} onClick={() => onChoose(choice)}>{name}</button>
      ))}
    </div>
  );
}
