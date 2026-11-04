import { useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, CircleAlert, GitBranch, Workflow } from "lucide-react";
import { type FormEvent, type ReactNode, useState } from "react";
import { Link, useNavigate } from "react-router";
import { addService, placeService } from "../api/client";
import type { AddServiceRequest, AddServiceResponse, Environment, GitConnection, GitRepo, ServiceDraft, WorkloadType } from "../api/contract";
import { queryKeys, useEnvironments, useGitConnections, useGitRepos, useService, useServices, useTargets } from "../api/queries";
import { cx } from "../lib/cx";
import { CommandBlock } from "../targets/CommandBlock";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Checkbox } from "../ui/Checkbox";
import { Field } from "../ui/Field";
import { Input } from "../ui/Input";
import { Page, PageHeader } from "../ui/Page";
import { SearchInput } from "../ui/SearchInput";
import { SegmentedControl } from "../ui/SegmentedControl";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { toast } from "../ui/Toast";
import { PlacementPicker } from "./PlacementPicker";
import { workloadLabel } from "./service";
import styles from "./AddServiceScreen.module.css";

type Source = "gitlab" | "ci";
const steps = ["Source", "Details", "Connect"] as const;

const back = (
  <Button asChild variant="ghost" size="sm">
    <Link to="/services">
      <ArrowLeft aria-hidden="true" /> Services
    </Link>
  </Button>
);

/** Adding a service: where its code is, what it is, then the first sync and where it runs. */
export function AddServiceScreen() {
  const connections = useGitConnections();
  const gitlab = connections.data?.[0] ?? null;
  const [source, setSource] = useState<Source>("gitlab");
  const [step, setStep] = useState(0);
  const [result, setResult] = useState<AddServiceResponse | null>(null);

  function added(next: AddServiceResponse) {
    setResult(next);
    setStep(2);
  }

  return (
    <Page>
      <PageHeader back={back} title="Add a service" documentTitle="Add a service" />
      <ol className={styles.steps} aria-label="Steps">
        {steps.map((label, i) => (
          <li key={label} className={cx(styles.step, i === step && styles.current, i < step && styles.done)} aria-current={i === step ? "step" : undefined}>
            <span className={styles.stepNumber}>{i + 1}</span>
            {label}
          </li>
        ))}
      </ol>

      {step === 0 && <ChooseSource gitlab={gitlab} source={source} onChange={setSource} onNext={() => setStep(1)} />}
      {step === 1 &&
        (source === "gitlab" && gitlab ? (
          <FromGitLab connection={gitlab} onBack={() => setStep(0)} onAdded={added} />
        ) : (
          <FromCI onBack={() => setStep(0)} onAdded={added} />
        ))}
      {step === 2 && result && <Connecting result={result} />}
    </Page>
  );
}

function ChooseSource({ gitlab, source, onChange, onNext }: { gitlab: GitConnection | null; source: Source; onChange: (s: Source) => void; onNext: () => void }) {
  const options = [
    {
      value: "gitlab" as const,
      icon: GitBranch,
      title: "GitLab",
      body: gitlab
        ? `Connected to ${gitlab.url.replace(/^https?:\/\//, "")} as ${gitlab.account}, read-only. RAS picks up release.ras.yaml from each push.`
        : "Connect GitLab with a read-only token first.",
      disabled: !gitlab,
    },
    {
      value: "ci" as const,
      icon: Workflow,
      title: "Any Git host, through CI",
      body: "GitHub, Bitbucket, or anything else. Your pipeline runs ras sync with a token, and RAS never reads your repo.",
      disabled: false,
    },
  ];
  return (
    <div className={styles.stack}>
      <fieldset className={styles.choices}>
        <legend className={styles.legend}>Where is the code?</legend>
        {options.map((o) => (
          <label key={o.value} className={cx(styles.choice, source === o.value && styles.selected, o.disabled && styles.disabled)}>
            <input type="radio" name="source" value={o.value} checked={source === o.value} disabled={o.disabled} onChange={() => onChange(o.value)} className={styles.radio} />
            <o.icon aria-hidden="true" className={styles.choiceIcon} />
            <span className={styles.choiceText}>
              <span className={styles.choiceTitle}>{o.title}</span>
              <span className={styles.choiceBody}>{o.body}</span>
            </span>
          </label>
        ))}
      </fieldset>
      <div className={styles.actions}>
        <Button variant="neutral" onClick={onNext}>
          Continue
        </Button>
      </div>
    </div>
  );
}

/** What release.ras.yaml will say, for a repo that doesn't have one yet. */
function useDraft(environments: Environment[]) {
  const [id, setId] = useState("");
  const [runs, setRuns] = useState<WorkloadType>("systemd");
  const [owner, setOwner] = useState("");
  const [path, setPath] = useState<string[]>(() => environments.map((e) => e.name));
  const draft: ServiceDraft = { id: id.trim(), runs, owner: owner.trim() || null, path: environments.map((e) => e.name).filter((n) => path.includes(n)) };

  const fields = (
    <>
      <Field label="Name" hint="Releases, agents and the CLI refer to it by this name.">
        <Input mono value={id} placeholder="checkout-api" onChange={(e) => setId(e.target.value.toLowerCase())} />
      </Field>
      <div className={styles.block}>
        <span className={styles.label}>Runs as</span>
        <SegmentedControl
          aria-label="Runs as"
          value={runs}
          onValueChange={(next) => setRuns(next as WorkloadType)}
          options={(Object.keys(workloadLabel) as WorkloadType[]).map((w) => ({ value: w, label: workloadLabel[w] }))}
        />
        <p className={styles.note}>{runs === "worker" ? "Runs on Cloudflare targets." : "Runs on bare-metal and VM targets."}</p>
      </div>
      <Field label="Owner" hint="The team that answers for it. Optional.">
        <Input value={owner} placeholder="payments-team" onChange={(e) => setOwner(e.target.value)} />
      </Field>
      <div className={styles.block}>
        <span className={styles.label}>Path</span>
        <div className={styles.inline}>
          {environments.map((e, i) => (
            <Checkbox
              key={e.name}
              label={`${i + 1}. ${e.name}`}
              checked={path.includes(e.name)}
              onCheckedChange={(on) => setPath(on ? [...path, e.name] : path.filter((p) => p !== e.name))}
            />
          ))}
        </div>
        <p className={styles.note}>Environments it goes through, in this order. Rollout and gates for each come later in the file.</p>
      </div>
    </>
  );
  return { draft, fields };
}

function useSubmit(onAdded: (result: AddServiceResponse) => void) {
  const queryClient = useQueryClient();
  const [failure, setFailure] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  async function submit(request: AddServiceRequest) {
    setPending(true);
    setFailure(null);
    try {
      const result = await addService(request);
      void queryClient.invalidateQueries({ queryKey: queryKeys.services, exact: true });
      onAdded(result);
    } catch (error) {
      setFailure(error instanceof Error ? error.message : String(error));
    } finally {
      setPending(false);
    }
  }

  const error = failure && (
    <p className={styles.error} role="alert">
      <CircleAlert aria-hidden="true" className={styles.errorIcon} />
      {failure}
    </p>
  );
  return { submit, pending, error };
}

function FromGitLab({ connection, onBack, onAdded }: { connection: GitConnection; onBack: () => void; onAdded: (r: AddServiceResponse) => void }) {
  const repos = useGitRepos(connection.id);
  const environments = useEnvironments();
  const services = useServices();
  const [search, setSearch] = useState("");
  const [repo, setRepo] = useState<GitRepo | null>(null);
  const [path, setPath] = useState("/");
  const { submit, pending, error } = useSubmit(onAdded);

  if (!repos.data || !environments.data) return <Skeleton height="var(--space-16)" radius="md" />;
  const shown = repos.data.filter((r) => r.name.toLowerCase().includes(search.trim().toLowerCase()));
  const found = repo?.releaseFile && path.trim() === "/" ? repo.releaseFile : null;

  return (
    <div className={styles.stack}>
      <div className={styles.block}>
        <span className={styles.label}>Repo</span>
        <SearchInput aria-label="Find a repo" placeholder="Find a repo" value={search} onValueChange={setSearch} />
        <Card padding="none">
          {shown.length === 0 ? (
            <p className={styles.empty}>No repo matches. RAS sees only the repos the GitLab token can read.</p>
          ) : (
            shown.map((r) => {
              // A repo whose root service is already in RAS can still hold others in subfolders; only the root is taken.
              const added = (services.data ?? []).find((svc) => svc.repo.url === r.url && svc.repo.path === "/");
              return (
                <label key={r.name} className={cx(styles.repo, repo?.name === r.name && styles.selected, added && styles.disabled)}>
                  <input type="radio" name="repo" checked={repo?.name === r.name} disabled={added !== undefined} onChange={() => setRepo(r)} className={styles.radio} />
                  <span className={styles.repoName}>{r.name}</span>
                  <span className={styles.note}>
                    {added
                      ? `Added as ${added.id}`
                      : r.releaseFile
                        ? `release.ras.yaml · ${r.releaseFile.service}, ${workloadLabel[r.releaseFile.runs]}`
                        : "No release.ras.yaml yet"}
                  </span>
                </label>
              );
            })
          )}
        </Card>
      </div>

      {repo && (
        <Field label="Folder in the repo" hint="Where release.ras.yaml lives. / for the repo's root; a monorepo has one per service.">
          <Input mono value={path} onChange={(e) => setPath(e.target.value)} />
        </Field>
      )}

      {repo && (found ? <FoundFile repo={repo} /> : <DraftForGitLab key={repo.name} environments={environments.data} repo={repo} path={path} pending={pending} submit={submit} onBack={onBack} error={error} />)}

      {(!repo || found) && (
        <>
          {error}
          <div className={styles.actions}>
            <Button variant="ghost" onClick={onBack}>
              Back
            </Button>
            <Button
              variant="neutral"
              loading={pending}
              disabled={!found}
              onClick={() => repo && void submit({ connection: "gitlab", repo: repo.name, path: path.trim(), draft: null })}
            >
              {found ? `Add ${found.service}` : "Choose a repo"}
            </Button>
          </div>
        </>
      )}
    </div>
  );
}

function FoundFile({ repo }: { repo: GitRepo }) {
  if (!repo.releaseFile) return null;
  return (
    <p className={styles.found}>
      <StatusDot state="success" />
      Found {repo.releaseFile.path}: {repo.releaseFile.service}, a {workloadLabel[repo.releaseFile.runs]}. RAS reads it now and again on every push.
    </p>
  );
}

function DraftForGitLab(props: {
  environments: Environment[];
  repo: GitRepo;
  path: string;
  pending: boolean;
  submit: (r: AddServiceRequest) => Promise<void>;
  onBack: () => void;
  error: ReactNode;
}) {
  const { draft, fields } = useDraft(props.environments);
  return (
    <form
      className={styles.stack}
      noValidate
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        void props.submit({ connection: "gitlab", repo: props.repo.name, path: props.path.trim(), draft });
      }}
    >
      <p className={styles.note}>There's no release.ras.yaml at {props.path.trim() || "/"} yet. Describe the service and RAS writes the file for you to commit.</p>
      {fields}
      {props.error}
      <div className={styles.actions}>
        <Button variant="ghost" onClick={props.onBack}>
          Back
        </Button>
        <Button type="submit" variant="neutral" loading={props.pending}>
          Get the file
        </Button>
      </div>
    </form>
  );
}

function FromCI({ onBack, onAdded }: { onBack: () => void; onAdded: (r: AddServiceResponse) => void }) {
  const environments = useEnvironments();
  if (!environments.data) return <Skeleton height="var(--space-16)" radius="md" />;
  return <CIForm environments={environments.data} onBack={onBack} onAdded={onAdded} />;
}

function CIForm({ environments, onBack, onAdded }: { environments: Environment[]; onBack: () => void; onAdded: (r: AddServiceResponse) => void }) {
  const [repoUrl, setRepoUrl] = useState("");
  const [path, setPath] = useState("/");
  const { draft, fields } = useDraft(environments);
  const { submit, pending, error } = useSubmit(onAdded);

  return (
    <form
      className={styles.stack}
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        void submit({ connection: "ci", repoUrl, path: path.trim(), draft });
      }}
    >
      <Field label="Repo" hint="Its web address. RAS links to it, and never reads it.">
        <Input mono value={repoUrl} autoFocus placeholder="https://github.com/acme/checkout-api" onChange={(e) => setRepoUrl(e.target.value)} />
      </Field>
      <Field label="Folder in the repo" hint="Where release.ras.yaml will live. / for the repo's root.">
        <Input mono value={path} onChange={(e) => setPath(e.target.value)} />
      </Field>
      {fields}
      {error}
      <div className={styles.actions}>
        <Button variant="ghost" onClick={onBack}>
          Back
        </Button>
        <Button type="submit" variant="neutral" loading={pending}>
          Get the setup
        </Button>
      </div>
    </form>
  );
}

/** The file and CI job to add, then the service as its first sync lands, then where it runs. */
function Connecting({ result }: { result: AddServiceResponse }) {
  const service = useService(result.service.id);
  const environments = useEnvironments();
  const targets = useTargets();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [placement, setPlacement] = useState(result.service.placement);
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const current = service.data ?? result.service;
  const where = current.repo.path === "/" ? "the repo's root" : current.repo.path;

  async function place() {
    setPending(true);
    setFailure(null);
    try {
      const next = await placeService(current.id, placement);
      queryClient.setQueryData(queryKeys.service(current.id), next);
      void queryClient.invalidateQueries({ queryKey: queryKeys.services, exact: true });
      toast({ title: `${current.id} placed`, tone: "success" });
      void navigate(`/services/${current.id}`);
    } catch (error) {
      setFailure(error instanceof Error ? error.message : String(error));
    } finally {
      setPending(false);
    }
  }

  return (
    <div className={styles.stack}>
      {result.setup && (
        <Card padding="lg" className={styles.stack}>
          <p className={styles.cardTitle}>Commit this as release.ras.yaml at {where}</p>
          <CommandBlock command={result.setup.file} label="file" />
          {result.setup.ciJob && (
            <>
              <p className={styles.cardTitle}>Add this to your pipeline, after each merge to main</p>
              <CommandBlock command={result.setup.ciJob} />
            </>
          )}
          {result.setup.token && (
            <>
              <p className={styles.cardTitle}>Save this token in CI as RAS_TOKEN</p>
              <CommandBlock command={result.setup.token} label="token" />
              <p className={styles.note}>It can only sync {current.id} and push its versions. RAS shows it once.</p>
            </>
          )}
        </Card>
      )}

      <Card padding="lg" className={styles.stack}>
        {current.status === "waiting-for-sync" ? (
          <p className={styles.state}>
            <StatusDot state="active" />
            <span className={styles.choiceTitle}>Waiting for the first sync</span>
            <span className={styles.note}>{current.connection === "gitlab" ? "RAS reads the file on the next push." : "RAS reads the file when CI runs ras sync."}</span>
          </p>
        ) : (
          <>
            <p className={styles.state}>
              <StatusDot state="success" />
              <span className={styles.choiceTitle}>{current.id} synced</span>
              <span className={styles.note}>
                {current.sync && `From commit ${current.sync.commit}.`} Where should it run?
              </span>
            </p>
            {environments.data && targets.data && (
              <PlacementPicker service={current} environments={environments.data} targets={targets.data} value={placement} onChange={setPlacement} />
            )}
            {failure && (
              <p className={styles.error} role="alert">
                <CircleAlert aria-hidden="true" className={styles.errorIcon} />
                {failure}
              </p>
            )}
            <div className={styles.actions}>
              <Button asChild variant="ghost">
                <Link to={`/services/${current.id}`}>Place later</Link>
              </Button>
              <Button variant="neutral" loading={pending} onClick={() => void place()}>
                Place {current.id}
              </Button>
            </div>
          </>
        )}
      </Card>
      <p className={styles.note}>Sample data: the commit and the CI run are simulated in this prototype.</p>
    </div>
  );
}
