import {
  pointerWithin,
  rectIntersection,
  type CollisionDetection,
  type DragMoveEvent,
} from "@dnd-kit/core";

/** A place in a column, counted without the ticket being dragged. */
export interface Drop {
  column: string;
  index: number;
}

/** What the board's droppables are: columns, and the cards in them. */
export interface DropData {
  type: "column" | "card";
  column: string;
}

/**
 * Finds the column under the pointer, and the place in it from how many of its
 * cards are above the middle of the dragged one.
 */
export const findDrop: CollisionDetection = (args) => {
  const data = (c: (typeof args.droppableContainers)[number]) =>
    c.data.current as DropData;
  const columns = {
    ...args,
    droppableContainers: args.droppableContainers.filter(
      (c) => data(c).type === "column"
    ),
  };
  const over = pointerWithin(columns)[0] ?? rectIntersection(columns)[0];
  const container = columns.droppableContainers.find((c) => c.id === over?.id);
  if (!container) return [];

  const { column } = data(container);
  const middle = args.collisionRect.top + args.collisionRect.height / 2;
  const index = args.droppableContainers.filter((c) => {
    const rect = args.droppableRects.get(c.id);
    return (
      data(c).type === "card" &&
      data(c).column === column &&
      c.id !== args.active.id &&
      rect !== undefined &&
      rect.top + rect.height / 2 < middle
    );
  }).length;
  const drop: Drop = { column, index };
  return [{ id: container.id, data: { drop } }];
};

/** The place findDrop found for a drag. */
export function dropOf(event: Pick<DragMoveEvent, "collisions">): Drop | null {
  return (event.collisions?.[0]?.data?.drop as Drop | undefined) ?? null;
}
