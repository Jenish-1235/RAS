import { SearchX } from "lucide-react";
import { Link } from "react-router";
import { Button } from "../ui/Button";
import { EmptyState } from "../ui/EmptyState";
import { Page } from "../ui/Page";

/** Any URL the dashboard doesn't know. */
export function NotFound() {
  return (
    <Page>
      <title>Page not found · RAS</title>
      <EmptyState
        icon={<SearchX />}
        title="This page doesn't exist"
        action={
          <Button asChild variant="secondary">
            <Link to="/">Go to the overview</Link>
          </Button>
        }
      >
        Check the link. If someone sent it to you, the release or target it pointed to may have a different name now.
      </EmptyState>
    </Page>
  );
}
