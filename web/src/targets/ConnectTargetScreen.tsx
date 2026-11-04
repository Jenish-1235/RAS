import { useQueryClient } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { type FormEvent, useState } from "react";
import { Link } from "react-router";
import { connectTarget } from "../api/client";
import type { ConnectTargetRequest, ConnectTargetResponse, TargetKind } from "../api/contract";
import { queryKeys, useTarget } from "../api/queries";
import { cx } from "../lib/cx";
import { formatClock } from "../lib/format";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Field } from "../ui/Field";
import { Input } from "../ui/Input";
import { Page, PageHeader } from "../ui/Page";
import { StatusDot } from "../ui/StatusDot";
import { CheckList } from "./CheckList";
import { CommandBlock } from "./CommandBlock";
import { KindIcon } from "./KindIcon";
import { strategyLabel, targetStatus } from "./target";
import styles from "./ConnectTargetScreen.module.css";

/** The kinds RAS connects today, grouped by how RAS controls them (docs/design/0001-targets.md). */
const families: { title: string; body: string; later?: string; kinds: { kind: TargetKind; title: string; body: string }[] }[] = [
  {
    title: "Platforms",
    body: "RAS drives the platform's own rollout through its API.",
    later: "Vercel, Netlify and Fly.io next.",
    kinds: [{ kind: "cloudflare", title: "Cloudflare Workers", body: "Paste a scoped API token. RAS deploys with Workers gradual deployments." }],
  },
  {
    title: "Your servers",
    body: "ras-agent runs on each machine and connects out to RAS.",
    kinds: [{ kind: "bare-metal", title: "Bare-metal hosts or VMs", body: "Run one command on each host, in a rack or a cloud. ras-agent deploys with systemd, in host batches." }],
  },
];

const steps = ["Kind", "Details", "Connect"] as const;
const namePattern = /^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$/;

const back = (
  <Button asChild variant="ghost" size="sm">
    <Link to="/targets">
      <ArrowLeft aria-hidden="true" /> Targets
    </Link>
  </Button>
);

/** Connecting a target, in three steps: what it is, what to call it, and the one command that connects it. */
export function ConnectTargetScreen() {
  const [kind, setKind] = useState<TargetKind>("cloudflare");
  const [step, setStep] = useState(0);
  const [result, setResult] = useState<ConnectTargetResponse | null>(null);

  return (
    <Page>
      <PageHeader back={back} title="Connect a target" documentTitle="Connect a target" />
      <ol className={styles.steps} aria-label="Steps">
        {steps.map((label, i) => (
          <li key={label} className={cx(styles.step, i === step && styles.current, i < step && styles.done)} aria-current={i === step ? "step" : undefined}>
            <span className={styles.stepNumber}>{i + 1}</span>
            {label}
          </li>
        ))}
      </ol>

      {step === 0 && <ChooseKind kind={kind} onChange={setKind} onNext={() => setStep(1)} />}
      {step === 1 && (
        <Details
          kind={kind}
          onBack={() => setStep(0)}
          onConnected={(r) => {
            setResult(r);
            setStep(2);
          }}
        />
      )}
      {step === 2 && result && (
        <Connecting
          result={result}
          onRestart={() => {
            setResult(null);
            setStep(0);
          }}
        />
      )}
    </Page>
  );
}

function ChooseKind({ kind, onChange, onNext }: { kind: TargetKind; onChange: (k: TargetKind) => void; onNext: () => void }) {
  return (
    <div className={styles.stack}>
      <fieldset className={styles.kinds}>
        <legend className={styles.legend}>What are you connecting?</legend>
        {families.map((family) => (
          <div key={family.title} className={styles.family}>
            <p className={styles.familyTitle}>
              {family.title} <span className={styles.familyBody}>{family.body}</span>
            </p>
            {family.kinds.map((option) => (
              <label key={option.kind} className={cx(styles.kind, kind === option.kind && styles.selected)}>
                <input
                  type="radio"
                  name="kind"
                  value={option.kind}
                  checked={kind === option.kind}
                  onChange={() => onChange(option.kind)}
                  className={styles.radio}
                />
                <KindIcon kind={option.kind} className={styles.kindIcon} />
                <span className={styles.kindText}>
                  <span className={styles.kindTitle}>{option.title}</span>
                  <span className={styles.kindBody}>{option.body}</span>
                </span>
              </label>
            ))}
            {family.later && <p className={styles.next}>{family.later}</p>}
          </div>
        ))}
      </fieldset>
      <p className={styles.next}>
        Coming next: cloud services (AWS ECS, AWS Lambda, Google Cloud Run, Azure Container Apps) and orchestrators (Kubernetes, Nomad).
      </p>
      <div className={styles.actions}>
        <Button variant="neutral" onClick={onNext}>
          Continue
        </Button>
      </div>
    </div>
  );
}

type DetailsProps = {
  kind: TargetKind;
  onBack: () => void;
  onConnected: (result: ConnectTargetResponse) => void;
};

function Details({ kind, onBack, onConnected }: DetailsProps) {
  const queryClient = useQueryClient();
  const [name, setName] = useState("");
  const [location, setLocation] = useState("");
  const [accountId, setAccountId] = useState("");
  const [apiToken, setApiToken] = useState("");
  const [nameError, setNameError] = useState<string | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!namePattern.test(name)) {
      setNameError("Use lowercase letters, digits and hyphens, for example fra-dc2.");
      return;
    }
    const request: ConnectTargetRequest =
      kind === "cloudflare" ? { kind, name, location, accountId: accountId.trim(), apiToken: apiToken.trim() } : { kind, name, location };
    setPending(true);
    setFailure(null);
    try {
      const result = await connectTarget(request);
      void queryClient.invalidateQueries({ queryKey: queryKeys.targets, exact: true });
      onConnected(result);
    } catch (error) {
      setFailure(error instanceof Error ? error.message : String(error));
    } finally {
      setPending(false);
    }
  }

  const cloudflareReady = kind !== "cloudflare" || (accountId.trim() !== "" && apiToken.trim() !== "");

  return (
    <form className={styles.stack} onSubmit={(e) => void submit(e)} noValidate>
      <Field label="Name" hint="How people and release paths refer to it." error={nameError ?? failure ?? undefined}>
        <Input
          mono
          value={name}
          autoFocus
          placeholder={kind === "bare-metal" ? "fra-dc2" : "edge"}
          onChange={(e) => {
            setName(e.target.value.toLowerCase());
            setNameError(null);
            setFailure(null);
          }}
        />
      </Field>
      <Field label="Location" hint="Where it is, in your words. Optional.">
        <Input
          value={location}
          placeholder={kind === "bare-metal" ? "Frankfurt DC2" : "Cloudflare global network"}
          onChange={(e) => setLocation(e.target.value)}
        />
      </Field>
      {kind === "cloudflare" && (
        <>
          <Field label="Account ID" hint="In the Cloudflare dashboard, on the right of your account's overview.">
            <Input mono value={accountId} onChange={(e) => setAccountId(e.target.value)} />
          </Field>
          <Field label="API token" hint="Create one under My Profile → API Tokens with Workers Scripts: Edit and Account Settings: Read.">
            <Input mono type="password" autoComplete="off" value={apiToken} onChange={(e) => setApiToken(e.target.value)} />
          </Field>
        </>
      )}
      <div className={styles.actions}>
        <Button variant="ghost" onClick={onBack}>
          Back
        </Button>
        <Button type="submit" variant="neutral" loading={pending} disabled={!cloudflareReady}>
          {kind === "cloudflare" ? "Connect" : "Get the install command"}
        </Button>
      </div>
    </form>
  );
}

/** The install command, then the target as it connects and its checks run. */
function Connecting({ result, onRestart }: { result: ConnectTargetResponse; onRestart: () => void }) {
  const target = useTarget(result.target.id);
  const current = target.data ?? result.target;
  const status = targetStatus[current.status];

  return (
    <div className={styles.stack}>
      {result.install.map((step) => (
        <Card key={step.command} padding="lg" className={styles.stack}>
          <p className={styles.cardTitle}>{step.label}</p>
          <CommandBlock command={step.command} />
          {result.tokenExpiresAt && (
            <p className={styles.note}>The command carries a one-time join token that works until {formatClock(result.tokenExpiresAt)}.</p>
          )}
        </Card>
      ))}

      <Card padding="lg" className={styles.stack}>
        <p className={styles.state}>
          <StatusDot state={status.state} />
          <span className={styles.kindTitle}>{current.name}</span>
          <span className={styles.kindBody}>{current.status === "ready" ? "is ready." : current.statusReason}</span>
        </p>
        {current.checks.length > 0 && <CheckList checks={current.checks} />}
        {current.status === "ready" && (
          <>
            <p className={styles.note}>
              Can run: {current.capabilities.map((c) => strategyLabel[c.strategy]).join(", ")}.
            </p>
            <div className={styles.actions}>
              <Button variant="ghost" onClick={onRestart}>
                Connect another
              </Button>
              <Button asChild variant="neutral">
                <Link to={`/targets/${current.id}`}>Open {current.name}</Link>
              </Button>
            </div>
          </>
        )}
      </Card>
      <p className={styles.note}>Sample data: the agent's connection is simulated in this prototype.</p>
    </div>
  );
}
