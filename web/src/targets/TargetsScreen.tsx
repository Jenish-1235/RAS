import { Copy, Server } from "lucide-react";
import type { Target } from "../api/contract";
import { useTargets, useWorkloads, useWorkspace } from "../api/queries";
import { providerName } from "../lib/format";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Eyebrow } from "../ui/Eyebrow";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { Status } from "../ui/Status";
import { toast } from "../ui/Toast";
import { Tooltip } from "../ui/Tooltip";
import { readinessStatus } from "./target";
import { TargetRow } from "./TargetRow";
import styles from "./TargetsScreen.module.css";

// Pinned to the version RAS is checked against, so the fix never installs an untested controller.
const argoRolloutsVersion = "v1.8.3";
const installArgoRollouts = `kubectl create namespace argo-rollouts && kubectl apply -n argo-rollouts -f https://github.com/argoproj/argo-rollouts/releases/download/${argoRolloutsVersion}/install.yaml`;

const loadingRows = [1, 2, 3, 4, 5];

/** Every cluster RAS deploys to, with the ones it can't release to first and how to fix them. */
export function TargetsScreen() {
  const workspace = useWorkspace();
  const targets = useTargets();
  const workloads = useWorkloads();

  const eyebrow = workspace.data?.environment ?? "";

  if (targets.isError) {
    return (
      <Page>
        <PageHeader eyebrow={eyebrow} title="Targets" documentTitle="Targets" />
        <Notice
          tone="danger"
          title="Couldn't load targets"
          action={<Button onClick={() => void targets.refetch()}>Try again</Button>}
        >
          {targets.error.message} Nothing changed on any cluster. If it keeps failing, check that the RAS server is
          running.
        </Notice>
      </Page>
    );
  }

  if (targets.isPending) {
    return (
      <Page>
        <PageHeader
          eyebrow={eyebrow}
          title="Targets"
          documentTitle="Targets"
          meta={<Skeleton width="200px" height="12px" />} />
        <section className={styles.section} aria-labelledby="targets-all">
          <Eyebrow id="targets-all" role="heading" aria-level={2}>
            All targets
          </Eyebrow>
          <Card padding="none" className={styles.targets} role="group" aria-busy="true" aria-label="Loading targets">
            <ListHead />
            {loadingRows.map((row) => (
              <div key={row} className={styles.row}>
                <div className={styles.identity}>
                  <Skeleton width="104px" height="14px" />
                  <Skeleton width="56px" height="12px" />
                </div>
                <div className={styles.facts}>
                  <div className={styles.location}>
                    <Skeleton width="120px" height="12px" />
                  </div>
                  <Skeleton width="128px" height="12px" />
                  <Skeleton width="40px" height="12px" />
                  <Skeleton width="16px" height="12px" />
                  <Skeleton width="56px" height="12px" />
                </div>
              </div>
            ))}
          </Card>
        </section>
      </Page>
    );
  }

  const all = targets.data;
  const needAttention = all.filter((t) => t.readiness.status !== "ready");
  const ready = all.length - needAttention.length;
  const providers = [...new Set(all.map((t) => providerName(t.provider)))].join(", ");

  return (
    <Page>
      <PageHeader
        eyebrow={eyebrow}
        title="Targets"
        documentTitle="Targets"
        meta={
          all.length > 0 && (
            <>
              <span className={styles.mono}>{ready}</span> of <span className={styles.mono}>{all.length}</span> ready ·{" "}
              {providers}
            </>
          )
        }
      />
      {all.length === 0 ? (
        <Card padding="none">
          <EmptyState icon={<Server />} title="No targets yet">
            Add a target in targets.ras.yaml, then RAS checks it can reach the cluster.
          </EmptyState>
        </Card>
      ) : (
        <div className={styles.sections}>
          {needAttention.length > 0 && (
            <section className={styles.section} aria-labelledby="targets-attention">
              <Eyebrow id="targets-attention" role="heading" aria-level={2}>
                Needs attention
              </Eyebrow>
              {needAttention.map((target) => (
                <AttentionCard key={target.id} target={target} />
              ))}
            </section>
          )}
          <section className={styles.section} aria-labelledby="targets-all">
            <Eyebrow id="targets-all" role="heading" aria-level={2}>
              All targets
            </Eyebrow>
            {workloads.isError && (
              <Notice
                tone="warning"
                title="Couldn't load workload counts"
                action={<Button onClick={() => void workloads.refetch()}>Try again</Button>}
              >
                {workloads.error.message} Readiness below is unaffected.
              </Notice>
            )}
            <Card padding="none" className={styles.targets}>
              <ListHead />
              <ul className={styles.list}>
                {all.map((target) => (
                  <TargetRow
                    key={target.id}
                    target={target}
                    workloadCount={workloads.data?.filter((w) => w.targetId === target.id).length}
                  />
                ))}
              </ul>
            </Card>
          </section>
        </div>
      )}
    </Page>
  );
}

/** Column labels for wide screens. Each row also carries its own labels, which screen readers use and phones show. */
function ListHead() {
  return (
    <div className={styles.head} aria-hidden="true">
      <Eyebrow>Target</Eyebrow>
      <div className={styles.facts}>
        <Eyebrow>Location</Eyebrow>
        <Eyebrow>Connection</Eyebrow>
        <Eyebrow>Argo Rollouts</Eyebrow>
        <Eyebrow>Workloads</Eyebrow>
        <Eyebrow>Last seen</Eyebrow>
      </div>
    </div>
  );
}

async function copyCommand(command: string) {
  try {
    await navigator.clipboard.writeText(command);
    toast({ title: "Command copied" });
  } catch {
    toast({
      tone: "danger",
      title: "Couldn't copy the command",
      description: "The browser blocked clipboard access. Select the command and copy it by hand.",
    });
  }
}

/** A target RAS can't release to: what's wrong, what it means for releases, and the exact fix. */
function AttentionCard({ target }: { target: Target }) {
  const { readiness } = target;
  if (readiness.status === "ready") return null;

  const headingId = `target-${target.id}`;

  return (
    <Card as="article" className={styles.attention} aria-labelledby={headingId}>
      <div className={styles.attentionHead}>
        <h3 id={headingId} className={styles.attentionName}>
          {target.name}
        </h3>
        <span className={styles.where}>
          {providerName(target.provider)} · <span className={styles.mono}>{target.region}</span>
        </span>
      </div>
      {readiness.status === "argo-rollouts-missing" ? (
        <>
          <Status state={readinessStatus[readiness.status].state} label="Argo Rollouts isn't installed" />
          <p className={styles.why}>RAS can't release here until it is. Releases skip this target.</p>
          <div className={styles.fix}>
            <Eyebrow>Fix</Eyebrow>
            <div className={styles.command}>
              {/* Scrolls inside the block rather than wrapping, so no flag or URL is ever broken mid-token. */}
              <code className={styles.code} tabIndex={0}>
                {installArgoRollouts}
              </code>
              <Tooltip content="Copy command">
                <Button
                  variant="ghost"
                  size="sm"
                  iconOnly
                  aria-label="Copy command"
                  onClick={() => void copyCommand(installArgoRollouts)}
                >
                  <Copy aria-hidden="true" />
                </Button>
              </Tooltip>
            </div>
          </div>
        </>
      ) : (
        <>
          <Status
            state={readinessStatus[readiness.status].state}
            label="RAS can't reach this cluster"
            detail={readiness.reason}
          />
          <p className={styles.why}>RAS can't release here until it can. Releases skip this target.</p>
          <div className={styles.fix}>
            <Eyebrow>Fix</Eyebrow>
            {/* An in-cluster target has no kubeconfig secret; RAS reaches it as its own service account. */}
            <p className={styles.fixText}>
              {target.connection === "kubeconfig" ? (
                <>
                  Check the kubeconfig secret for <span className={styles.mono}>{target.name}</span>.
                </>
              ) : (
                <>
                  Check that the service account RAS runs as can reach the Kubernetes API in{" "}
                  <span className={styles.mono}>{target.name}</span>.
                </>
              )}
            </p>
          </div>
        </>
      )}
    </Card>
  );
}
