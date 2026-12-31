import { createFileRoute } from "@tanstack/react-router";
import { AppError } from "~/components/AppError";
import { ModelsPage } from "~/components/ModelRouting";

export const Route = createFileRoute("/models")({
  component: ModelsPage,
  errorComponent: AppError,
});
