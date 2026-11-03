import { ArrowLeft, Pause, RotateCcw, ShieldCheck } from "lucide-react";
import { Button } from "../../ui/Button";
import { Card } from "../../ui/Card";
import { PageHeader } from "../../ui/Page";
import { Section, Specimen } from "../Section";

export function PageSection() {
  return (
    <Section
      id="page"
      number={13}
      title="Page anatomy"
      rule="Every screen opens the same way: where you are, what this is, the facts in one line, and what you can do. At most one red action."
    >
      <Specimen label="Detail page header">
        <Card padding="lg" style={{ width: "100%" }}>
          <PageHeader
            back={
              <Button variant="ghost" size="sm">
                <ArrowLeft aria-hidden="true" /> All releases
              </Button>
            }
            eyebrow="Release r-0142 · Push"
            title="checkout-api 2.3.0"
            meta="Replaces 2.2.1 · started by GitLab CI · 3 h 05 min ago"
            actions={
              <>
                <Button variant="danger">
                  <RotateCcw aria-hidden="true" /> Roll back
                </Button>
                <Button variant="secondary">
                  <Pause aria-hidden="true" /> Pause
                </Button>
                <Button variant="primary">
                  <ShieldCheck aria-hidden="true" /> Approve ring-2
                </Button>
              </>
            }
          />
        </Card>
      </Specimen>
      <Specimen label="List page header">
        <Card padding="lg" style={{ width: "100%" }}>
          <PageHeader eyebrow="Production" title="Releases" meta="3 in progress · 1 needs you · 24 finished this week" />
        </Card>
      </Specimen>
    </Section>
  );
}
