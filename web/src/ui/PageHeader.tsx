import styles from "./PageHeader.module.css";

type PageHeaderProps = {
  id: string;
  title: string;
  lead: string;
};

/** The title and one-line purpose at the top of every screen. `id` labels the screen's section. */
export function PageHeader({ id, title, lead }: PageHeaderProps) {
  return (
    <header>
      <h1 id={id} className={styles.title}>
        {title}
      </h1>
      <p className={styles.lead}>{lead}</p>
    </header>
  );
}
