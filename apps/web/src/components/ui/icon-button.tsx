import type * as React from "react";
import { Button, type ButtonProps } from "@/components/ui/button";
import {
  Tooltip,
  TooltipPopup,
  TooltipTrigger,
} from "@/components/ui/tooltip";

/** A button that is only an icon. Its name shows as a tooltip. */
export function IconButton({
  label,
  size = "icon",
  variant = "ghost",
  ...props
}: Omit<ButtonProps, "aria-label"> & { label: string }): React.ReactElement {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button aria-label={label} size={size} variant={variant} {...props} />
        }
      />
      <TooltipPopup>{label}</TooltipPopup>
    </Tooltip>
  );
}
