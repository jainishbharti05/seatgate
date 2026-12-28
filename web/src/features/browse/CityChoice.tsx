import styles from "./CityChoice.module.css";

export function CityChoice({ cities, value, onChoose }: { cities: string[]; value: string; onChoose: (city: string) => void }) {
  return (
    <label className={styles.city}>
      <span className="visually-hidden">City</span>
      <select className={styles.select} value={value} onChange={(e) => onChoose(e.target.value)}>
        {cities.map((name) => <option key={name}>{name}</option>)}
      </select>
    </label>
  );
}
