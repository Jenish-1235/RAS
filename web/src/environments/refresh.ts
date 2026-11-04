import type { QueryClient } from "@tanstack/react-query";
import { queryKeys } from "../api/queries";

/** After any environment change: the list, the environment and its history all move together. */
export function refreshEnvironments(queryClient: QueryClient, name: string): void {
  void queryClient.invalidateQueries({ queryKey: queryKeys.environments, exact: true });
  void queryClient.invalidateQueries({ queryKey: queryKeys.environment(name) });
}
