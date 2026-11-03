import { Copy } from "lucide-react";
import { Button } from "../ui/Button";
import { toast } from "../ui/Toast";
import { Tooltip } from "../ui/Tooltip";
import { VisuallyHidden } from "../ui/VisuallyHidden";
import styles from "./VersionTag.module.css";

type VersionTagProps = {
  tag: string;
  /** The version being replaced, shown first and quieter: "2.2.1 → 2.3.0". */
  from?: string;
  /**
   * The image digest the tag is pinned to, shortened, with the full value on hover and a copy button.
   * Leave it off inside a whole-row link: a button can't sit inside a link.
   */
  digest?: string;
};

/** "sha256:69b668f4…0c16e8" → "sha256:69b6…c16e8": enough to tell two images apart at a glance. */
function shorten(digest: string): string {
  const split = digest.indexOf(":") + 1;
  const hex = digest.slice(split);
  return hex.length <= 12 ? digest : `${digest.slice(0, split)}${hex.slice(0, 4)}…${hex.slice(-5)}`;
}

async function copy(digest: string) {
  try {
    await navigator.clipboard.writeText(digest);
    toast({ title: "Digest copied" });
  } catch {
    toast({
      tone: "danger",
      title: "Couldn't copy the digest",
      description: "The browser blocked clipboard access. Hover the digest to read it in full.",
    });
  }
}

/** A version in mono, optionally with the version it replaces and its pinned digest. */
export function VersionTag({ tag, from, digest }: VersionTagProps) {
  return (
    <span className={styles.tag}>
      {from && (
        <>
          <span className={styles.from}>{from}</span>
          <span className={styles.arrow} aria-hidden="true">
            →
          </span>
          <VisuallyHidden>to</VisuallyHidden>
        </>
      )}
      <span className={styles.version}>{tag}</span>
      {digest && (
        <span className={styles.digest}>
          <Tooltip content={<span className={styles.fullDigest}>{digest}</span>}>
            {/* Focusable so keyboard users can read the full digest too. */}
            <span className={styles.short} tabIndex={0}>
              {shorten(digest)}
            </span>
          </Tooltip>
          <Button variant="ghost" size="sm" iconOnly aria-label="Copy digest" onClick={() => void copy(digest)}>
            <Copy aria-hidden="true" />
          </Button>
        </span>
      )}
    </span>
  );
}
