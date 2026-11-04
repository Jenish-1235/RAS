import type { HTMLAttributes } from "react";
import { cx } from "../lib/cx";
import styles from "./Card.module.css";

export type CardPadding = "none" | "md" | "lg";

type CardProps = HTMLAttributes<HTMLElement> & {
  /** md for most cards, lg for a lone summary, none when rows run edge to edge. */
  padding?: CardPadding;
  as?: "div" | "article";
};

/**
 * The base surface: one idea, lifted off the canvas by a shadow rather than outlined.
 * Never nest cards. Divide the inside of one card with hairlines instead.
 */
export function Card({ padding = "md", as: Tag = "div", className, children, ...rest }: CardProps) {
  return (
    <Tag className={cx(styles.card, styles[padding], className)} {...rest}>
      {children}
    </Tag>
  );
}
