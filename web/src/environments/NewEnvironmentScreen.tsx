import { useQueryClient } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { createEnvironment } from "../api/client";
import { useEnvironments, useTargets } from "../api/queries";
import { Button } from "../ui/Button";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { toast } from "../ui/Toast";
import { EnvironmentForm, type TemplateName, templates } from "./EnvironmentForm";
import { refreshEnvironments } from "./refresh";

const back = (
  <Button asChild variant="ghost" size="sm">
    <Link to="/environments">
      <ArrowLeft aria-hidden="true" /> Environments
    </Link>
  </Button>
);

/** Creating an environment, from a blank page or a template. Creating never loosens a rule, so it applies at once. */
export function NewEnvironmentScreen() {
  const environments = useEnvironments();
  const targets = useTargets();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const template: TemplateName = params.get("template") === "staging" || params.get("template") === "production" ? (params.get("template") as TemplateName) : "blank";

  const failed = [environments, targets].find((q) => q.isError);

  return (
    <Page>
      <PageHeader back={back} title="New environment" documentTitle="New environment" />
      {failed ? (
        <Notice tone="danger" title="Couldn't load your targets" action={<Button onClick={() => void failed.refetch()}>Try again</Button>}>
          {failed.error?.message}
        </Notice>
      ) : !environments.data || !targets.data ? (
        <Skeleton height="var(--space-16)" radius="md" />
      ) : (
        <EnvironmentForm
          // A new template starts the form afresh.
          key={template}
          editing={null}
          initial={templates[template].request}
          environments={environments.data}
          targets={targets.data}
          template={template}
          onTemplate={(next) => setParams(next === "blank" ? {} : { template: next }, { replace: true })}
          submitLabel="Create environment"
          cancelTo="/environments"
          onSubmit={async (request) => {
            const created = await createEnvironment(request);
            refreshEnvironments(queryClient, created.name);
            toast({ title: `${created.name} created`, tone: "success" });
            void navigate(`/environments/${created.name}`);
          }}
        />
      )}
    </Page>
  );
}
