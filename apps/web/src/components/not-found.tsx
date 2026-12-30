import { Link } from "react-router";
import { Message } from "@/components/message";
import { Button } from "@/components/ui/button";
import { EmptyDescription } from "@/components/ui/empty";

export function NotFound() {
  return (
    <Message
      title="Not found"
      action={
        <Button variant="outline" render={<Link to="/" />}>
          Go home
        </Button>
      }
    >
      <EmptyDescription>
        This page doesn&apos;t exist, or the project may have been deleted.
      </EmptyDescription>
    </Message>
  );
}
