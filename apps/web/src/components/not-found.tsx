import { Link } from "react-router";
import { Message } from "@/components/message";

export function NotFound() {
  return (
    <Message title="Not found">
      <p className="mb-4 text-sm text-muted">
        This page doesn&apos;t exist, or the project may have been deleted.
      </p>
      <Link
        to="/"
        className="text-sm font-medium text-brand-600 hover:text-brand-700"
      >
        Go home
      </Link>
    </Message>
  );
}
