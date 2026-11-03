import { CircleCheck, OctagonAlert, X, type LucideIcon } from "lucide-react";
import { Toast } from "radix-ui";
import { useSyncExternalStore } from "react";
import { cx } from "../lib/cx";
import styles from "./Toast.module.css";

/**
 * neutral: a plain confirmation.
 * success: a change landed.
 * danger: an action failed. The description says what state things are in now.
 */
export type ToastTone = "neutral" | "success" | "danger";

type ToastOptions = {
  title: string;
  description?: string;
  tone?: ToastTone;
};

type ToastEntry = {
  id: number;
  title: string;
  description?: string;
  tone: ToastTone;
  open: boolean;
};

// The store lives at module level so any code, not only components, can raise a toast.
let entries: ToastEntry[] = [];
let nextId = 0;
const listeners = new Set<() => void>();

function setEntries(next: ToastEntry[]) {
  entries = next;
  listeners.forEach((listener) => listener());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

function getEntries() {
  return entries;
}

function close(id: number) {
  setEntries(entries.map((entry) => (entry.id === id ? { ...entry, open: false } : entry)));
}

function remove(id: number) {
  setEntries(entries.filter((entry) => entry.id !== id));
}

/**
 * Confirms what just happened and what it means, then goes away on its own.
 * A danger toast stays until it is dismissed.
 * Call it from anywhere; the <Toaster /> at the app root shows it.
 */
export function toast({ title, description, tone = "neutral" }: ToastOptions) {
  setEntries([...entries, { id: nextId++, title, description, tone, open: true }]);
}

const icons: Partial<Record<ToastTone, LucideIcon>> = {
  success: CircleCheck,
  danger: OctagonAlert,
};

/** Shows the toasts raised with toast(). Mount it once, at the app root. */
export function Toaster() {
  const current = useSyncExternalStore(subscribe, getEntries);

  return (
    <Toast.Provider duration={4000} swipeDirection="down">
      {current.map(({ id, title, description, tone, open }) => {
        const Icon = icons[tone];
        return (
          <Toast.Root
            key={id}
            open={open}
            onOpenChange={(next) => {
              if (!next) close(id);
            }}
            // A closed toast stays mounted until its exit animation finishes, then leaves the store.
            onAnimationEnd={(event) => {
              if (!open && event.target === event.currentTarget) remove(id);
            }}
            // A failure stays until dismissed so it can be read and acted on; confirmations time out.
            duration={tone === "danger" ? Infinity : undefined}
            // A failure interrupts the screen reader; confirmations wait their turn.
            type={tone === "danger" ? "foreground" : "background"}
            className={styles.toast}
          >
            {Icon && <Icon className={cx(styles.icon, styles[tone])} aria-hidden="true" />}
            <div className={styles.content}>
              <Toast.Title className={styles.title}>{title}</Toast.Title>
              {description && <Toast.Description className={styles.description}>{description}</Toast.Description>}
            </div>
            <Toast.Close className={styles.close} aria-label="Dismiss">
              <X aria-hidden="true" />
            </Toast.Close>
          </Toast.Root>
        );
      })}
      <Toast.Viewport className={styles.viewport} />
    </Toast.Provider>
  );
}
