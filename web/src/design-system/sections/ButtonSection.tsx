import { ArrowRight, RotateCcw, ShieldCheck, Settings } from "lucide-react";
import { Button, type ButtonVariant } from "../../ui/Button";
import { Section, Specimen } from "../Section";

const variants: { variant: ButtonVariant; label: string; use: string }[] = [
  { variant: "primary", label: "Approve ring-2", use: "Primary · the one red action" },
  { variant: "neutral", label: "Promote to EU", use: "Neutral · confirm" },
  { variant: "secondary", label: "View evidence", use: "Secondary · default" },
  { variant: "ghost", label: "Cancel", use: "Ghost · utility" },
  { variant: "danger", label: "Roll back", use: "Danger · destructive, red text until hover" },
];

export function ButtonSection() {
  return (
    <Section
      id="buttons"
      number={4}
      title="Buttons"
      rule="Name the consequence: “Roll back eu-west-1”, never “Submit”. One primary per view. Destructive actions stay quiet, with only their label in red, until hover and always confirm."
    >
      {variants.map((v) => (
        <Specimen key={v.variant} label={v.use}>
          <Button variant={v.variant}>{v.label}</Button>
          <Button variant={v.variant} disabled>
            {v.label}
          </Button>
          <Button variant={v.variant} loading>
            {v.label}
          </Button>
        </Specimen>
      ))}
      <Specimen label="Sizes · 28 / 32 / 40">
        <Button size="sm">Pause</Button>
        <Button size="md">Pause</Button>
        <Button size="lg">Pause</Button>
      </Specimen>
      <Specimen label="With icons">
        <Button variant="primary">
          <ShieldCheck aria-hidden="true" /> Approve ring-2
        </Button>
        <Button variant="danger">
          <RotateCcw aria-hidden="true" /> Roll back eu-west-1
        </Button>
        <Button variant="ghost" iconOnly aria-label="Settings">
          <Settings aria-hidden="true" />
        </Button>
        <Button variant="secondary" iconOnly size="sm" aria-label="Settings">
          <Settings aria-hidden="true" />
        </Button>
      </Specimen>
      <Specimen label="As a link · navigation">
        <Button asChild variant="secondary">
          <a href="#buttons">
            Review evidence <ArrowRight aria-hidden="true" />
          </a>
        </Button>
      </Specimen>
    </Section>
  );
}
