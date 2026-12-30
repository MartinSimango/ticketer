import type { Ticket } from "./types";

/** "1 ticket", "2 tickets". */
export function countOf(n: number, thing: string): string {
  return `${n} ${thing}${n === 1 ? "" : "s"}`;
}

/** A column's tickets in order. */
export function inColumn(tickets: Ticket[], slug: string): Ticket[] {
  return tickets
    .filter((t) => t.status === slug)
    .sort((a, b) => a.position - b.position);
}

/**
 * Puts a ticket at a place in a column, or at its end without one, the way the
 * API's move endpoint does.
 */
export function placeTicket(
  tickets: Ticket[],
  id: string,
  status: string,
  position = Infinity
): Ticket[] {
  const ticket = tickets.find((t) => t.id === id);
  if (!ticket) return tickets;
  const order = inColumn(tickets, status).filter((t) => t.id !== id);
  order.splice(position, 0, ticket);
  const positions = new Map(order.map((t, i) => [t.id, i]));
  return tickets.map((t) => {
    const at = positions.get(t.id);
    return at === undefined ? t : { ...t, status, position: at };
  });
}

/**
 * Turns a place among a column's visible cards into a place among all of them,
 * since a label filter can hide some, and others may have changed them since the
 * drag began. Neither list has the ticket being moved.
 */
export function fullPosition(
  all: Ticket[],
  visible: Ticket[],
  index: number
): number {
  const places = new Map(all.map((t, i) => [t.id, i]));
  const next = visible.slice(index).find((t) => places.has(t.id));
  if (next) return places.get(next.id)!;
  const last = visible.findLast((t) => places.has(t.id));
  return last ? places.get(last.id)! + 1 : all.length;
}

/** Tickets by label. One with several labels is in several groups. */
export function groupByLabel(tickets: Ticket[]): [string, Ticket[]][] {
  const groups = new Map<string, Ticket[]>();
  for (const t of tickets) {
    for (const label of t.labels.length ? t.labels : ["(no label)"]) {
      const group = groups.get(label);
      if (group) group.push(t);
      else groups.set(label, [t]);
    }
  }
  return [...groups];
}
