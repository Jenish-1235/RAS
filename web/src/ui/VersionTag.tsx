import type { Version } from "../api/contract";
import styles from "./VersionTag.module.css";

/** A version tag with its pinned digest one hover away. */
export function VersionTag({ version }: { version: Version }) {
  return (
    <span className={styles.tag} title={version.digest}>
      {version.tag}
    </span>
  );
}
