import { Copy } from "lucide-react";
import { Button } from "../ui/Button";
import { toast } from "../ui/Toast";
import styles from "./CommandBlock.module.css";

/**
 * A command to copy and run, kept on one line and scrollable so nothing breaks mid-token.
 * Also holds a short file to copy, such as a starter ras.yaml; label names what's copied.
 */
export function CommandBlock({ command, label = "command" }: { command: string; label?: string }) {
  async function copy() {
    try {
      await navigator.clipboard.writeText(command);
      toast({ title: `Copied the ${label}`, tone: "success" });
    } catch {
      toast({ title: "Couldn't copy", description: "Select the command and copy it by hand.", tone: "danger" });
    }
  }

  return (
    <div className={styles.block}>
      <pre className={styles.command}>{command}</pre>
      <Button iconOnly size="sm" variant="ghost" aria-label={`Copy the ${label}`} onClick={() => void copy()}>
        <Copy aria-hidden="true" />
      </Button>
    </div>
  );
}
