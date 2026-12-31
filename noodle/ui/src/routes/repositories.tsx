import { createFileRoute } from "@tanstack/react-router";
import { RepositorySettingsPage } from "~/components/RepositorySettings";
import { AppError } from "~/components/AppError";

export const Route = createFileRoute("/repositories")({
  component: RepositorySettingsPage,
  errorComponent: AppError,
});
