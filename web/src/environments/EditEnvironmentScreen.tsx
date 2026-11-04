import { useQueryClient } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { Link, useNavigate, useParams } from "react-router";
import { deleteEnvironment, updateEnvironment } from "../api/client";
import type { Environment } from "../api/contract";
import { useEnvironment, useEnvironments, useTargets } from "../api/queries";
import { Button } from "../ui/Button";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { toast } from "../ui/Toast";
import { EnvironmentForm } from "./EnvironmentForm";
import { refreshEnvironments } from "./refresh";
import styles from "./EditEnvironmentScreen.module.css";

/** Editing an environment's targets and rules. Loosening waits for another person; the page says so before and after. */
export function EditEnvironmentScreen() {
  const { name = "" } = useParams();
  const environment = useEnvironment(name);
  const environments = useEnvironments();
  const targets = useTargets();
  const queryClient = useQueryClient();
  const navigate = useNavigate();

  const back = (
    <Button asChild variant="ghost" size="sm">
      <Link to={`/environments/${name}`}>
        <ArrowLeft aria-hidden="true" /> {name}
      </Link>
    </Button>
  );
  const failed = [environment, environments, targets].find((q) => q.isError);
  const env = environment.data;

  return (
    <Page>
      <PageHeader back={back} title={`Edit ${name}`} documentTitle={`Edit ${name} · Environments`} />
      {failed ? (
        <Notice tone="danger" title="Couldn't load this environment" action={<Button onClick={() => void failed.refetch()}>Try again</Button>}>
          {failed.error?.message}
        </Notice>
      ) : env === undefined || !environments.data || !targets.data ? (
        <Skeleton height="var(--space-16)" radius="md" />
      ) : env === null ? (
        <Notice tone="warning" title={`There's no environment ${name}`}>
          It may have been deleted. <Link to="/environments">See every environment</Link>.
        </Notice>
      ) : env.pendingChange ? (
        <Notice tone="warning" title="A change is waiting for approval">
          Approve, reject or withdraw it on <Link to={`/environments/${name}`}>{name}</Link> before making another.
        </Notice>
      ) : (
        <div className={styles.stack}>
          <EnvironmentForm
            editing={env}
            initial={env}
            environments={environments.data}
            targets={targets.data}
            submitLabel="Save changes"
            cancelTo={`/environments/${name}`}
            onSubmit={async (request) => {
              const { name: _, ...spec } = request;
              const result = await updateEnvironment(name, spec);
              refreshEnvironments(queryClient, name);
              toast(
                result.pendingChange
                  ? { title: "Waiting for another person to approve", description: result.pendingChange.loosens.join(" · "), tone: "neutral" }
                  : { title: "Changes saved", tone: "success" },
              );
              void navigate(`/environments/${name}`);
            }}
          />
          <DeleteEnvironment environment={env} />
        </div>
      )}
    </Page>
  );
}

function DeleteEnvironment({ environment }: { environment: Environment }) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const hasRules = environment.approval !== null || environment.requires.length > 0 || environment.freezeWindows.length > 0;

  return (
    <section className={styles.danger} aria-labelledby="delete-heading">
      <div>
        <h2 id="delete-heading" className={styles.heading}>
          Delete {environment.name}
        </h2>
        <p className={styles.note}>
          Its targets stop taking releases until they're in another environment.
          {hasRules && " It has rules, so deleting it waits for another person to approve."}
        </p>
      </div>
      <ConfirmDialog
        tone="danger"
        title={`Delete ${environment.name}?`}
        description={
          hasRules
            ? "This removes its rules too, so another person has to approve it first. Until then nothing changes."
            : "Its targets stop taking releases until they're in another environment. What runs there keeps running."
        }
        confirmLabel={hasRules ? "Ask to delete" : `Delete ${environment.name}`}
        onConfirm={async () => {
          const result = await deleteEnvironment(environment.name);
          refreshEnvironments(queryClient, environment.name);
          if (result.pendingChange) {
            toast({ title: "Waiting for another person to approve", description: `Deletes ${environment.name}`, tone: "neutral" });
            void navigate(`/environments/${environment.name}`);
          } else {
            toast({ title: `${environment.name} deleted`, tone: "success" });
            void navigate("/environments");
          }
        }}
        trigger={<Button variant="danger">Delete</Button>}
      />
    </section>
  );
}
