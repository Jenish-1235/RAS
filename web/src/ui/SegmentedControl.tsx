import { ToggleGroup } from "radix-ui";
import { useEffect, useRef } from "react";
import { cx } from "../lib/cx";
import styles from "./SegmentedControl.module.css";

export type SegmentedControlOption = {
  value: string;
  label: string;
  /** What is behind the option, shown in mono after the label. */
  count?: number;
};

export type SegmentedControlSize = "sm" | "md";

type SegmentedControlProps = {
  options: SegmentedControlOption[];
  value: string;
  onValueChange: (value: string) => void;
  /** Names the choice for screen readers, such as "Filter releases". */
  "aria-label": string;
  size?: SegmentedControlSize;
};

/**
 * One choice among two to five options that always has an answer, such as a
 * list filter. For switching between views of the same page, use Tabs.
 */
export function SegmentedControl({
  options,
  value,
  onValueChange,
  "aria-label": ariaLabel,
  size = "md",
}: SegmentedControlProps) {
  const scrollerRef = useRef<HTMLDivElement>(null);

  // Marks the scroller while options are hidden past its right edge, so CSS can fade that edge.
  useEffect(() => {
    const scroller = scrollerRef.current;
    if (!scroller) return;
    const update = () =>
      scroller.toggleAttribute("data-more", scroller.scrollLeft + scroller.clientWidth < scroller.scrollWidth - 1);

    const observer = new ResizeObserver(update);
    observer.observe(scroller);
    if (scroller.firstElementChild) observer.observe(scroller.firstElementChild);
    scroller.addEventListener("scroll", update, { passive: true });
    return () => {
      observer.disconnect();
      scroller.removeEventListener("scroll", update);
    };
  }, []);

  return (
    <div ref={scrollerRef} className={styles.scroller}>
      <ToggleGroup.Root
        type="single"
        value={value}
        // Radix emits "" when the selected segment is clicked again; a segmented control can't be emptied.
        onValueChange={(next) => next && onValueChange(next)}
        aria-label={ariaLabel}
        className={cx(styles.track, styles[size])}
      >
        {options.map((option) => (
          <ToggleGroup.Item key={option.value} value={option.value} className={styles.segment}>
            {option.label}
            {option.count !== undefined && <span className={styles.count}>{option.count}</span>}
          </ToggleGroup.Item>
        ))}
      </ToggleGroup.Root>
    </div>
  );
}
