import { Boxes, ChevronRight, Plus } from "lucide-react";
import { Link } from "react-router";
import type { Environment, Release, Service, Workload } from "../api/contract";
import { useEnvironments, useReleases, useServices, useWorkloads } from "../api/queries";
import { needsYou } from "../releases/release";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { latestRelease, reach, serviceStatus, stagesOf } from "./service";
import { WorkloadBadge } from "./WorkloadBadge";
import styles from "./ServicesScreen.module.css";

const add = (
  <Button asChild variant="neutral">
    <Link to="/services/new">
      <Plus aria-hidden="true" /> Add service
    </Link>
  </Button>
);

/** Every service, answering how far its newest version got and whether it needs anyone. */
export function ServicesScreen() {
  const services = useServices();
  const environments = useEnvironments();
  const releases = useReleases();
  const workloads = useWorkloads();

  if (services.isError) {
    return (
      <Page>
        <PageHeader title="Services" documentTitle="Services" actions={add} />
        <Notice tone="danger" title="Couldn't load services" action={<Button onClick={() => void services.refetch()}>Try again</Button>}>
          {services.error.message}
        </Notice>
      </Page>
    );
  }

  const all = services.data;
  const waiting = (releases.data ?? []).filter((r) => needsYou(r)).length;
  const meta = all && all.length > 0 && (waiting > 0 ? `${waiting} ${waiting === 1 ? "needs" : "need"} you` : "Nothing needs you");

  return (
    <Page>
      <PageHeader title="Services" documentTitle="Services" meta={meta} actions={add} />
      {!all ? (
        <Skeleton height="var(--space-16)" radius="md" />
      ) : all.length === 0 ? (
        <EmptyState icon={<Boxes />} title="No services yet" action={add}>
          A service is something you ship. Add one from GitLab, or from any Git host through CI.
        </EmptyState>
      ) : (
        <Card padding="none">
          {all.map((service) => (
            <ServiceLine
              key={service.id}
              service={service}
              environments={environments.data ?? []}
              releases={releases.data ?? []}
              workloads={workloads.data ?? []}
            />
          ))}
        </Card>
      )}
    </Page>
  );
}

function ServiceLine({ service, environments, releases, workloads }: { service: Service; environments: Environment[]; releases: Release[]; workloads: Workload[] }) {
  const latest = latestRelease(service, releases);
  const status = serviceStatus(service, latest);
  const runningOn = workloads.filter((w) => w.serviceId === service.id && w.stable.tag === latest?.version.tag).map((w) => w.targetId);
  const where = latest && reach(runningOn, stagesOf(service, environments));

  return (
    <Link to={`/services/${service.id}`} className={styles.line}>
      <span className={styles.name}>{service.id}</span>
      <span className={styles.kind}>
        <WorkloadBadge runs={service.runs} />
      </span>
      <span className={styles.muted}>
        {service.status === "waiting-for-sync" ? (
          `Waiting for release.ras.yaml from ${service.repo.name}`
        ) : latest ? (
          <>
            <span className={styles.version}>{latest.version.tag}</span>
            {where ? ` in ${where}` : " isn't running anywhere"}
          </>
        ) : (
          "No releases yet"
        )}
      </span>
      <span className={styles.status}>
        <StatusDot state={status.state} />
        {status.label}
      </span>
      <ChevronRight className={styles.chevron} aria-hidden="true" />
    </Link>
  );
}
