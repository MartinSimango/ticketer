import * as React from "react";
import { Link, useLocation, useNavigate } from "react-router";
import {
  Inbox,
  LayoutGrid,
  MessageCircleQuestion,
  Plus,
  Search,
  Settings as SettingsIcon,
  Tag,
  Trash2,
  type LucideIcon,
} from "lucide-react";
import { errorMessage } from "@/api/client";
import { ConnectionStatus } from "@/components/connection-status";
import { FormDialog } from "@/components/form-dialog";
import { Button } from "@/components/ui/button";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from "@/components/ui/input-group";
import {
  Sidebar,
  SidebarContent,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
} from "@/components/ui/sidebar";
import { useSidebar } from "@/components/ui/sidebar-context";
import { countWaiting, useQuestions } from "@/components/use-waiting";
import type { Project } from "@/lib/types";
import { cn } from "@/lib/utils";
import { projectsStore } from "@/store/projects";

export function AppSidebar({ projects }: { projects: Project[] }) {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const activeKey = React.useMemo(() => {
    const m = pathname.match(/^\/projects\/([^/]+)/);
    return m?.[1] ? decodeURIComponent(m[1]) : undefined;
  }, [pathname]);
  const [newOpen, setNewOpen] = React.useState(false);
  const [key, setKey] = React.useState("");
  const [name, setName] = React.useState("");
  const [creating, setCreating] = React.useState(false);
  const [error, setError] = React.useState("");
  const [query, setQuery] = React.useState("");
  const [toDelete, setToDelete] = React.useState<Project | null>(null);
  const [deleting, setDeleting] = React.useState(false);
  const [deleteError, setDeleteError] = React.useState("");

  async function createProject(e: React.FormEvent) {
    e.preventDefault();
    if (creating) return;
    setCreating(true);
    setError("");
    try {
      const project = await projectsStore.create({ key, name });
      setNewOpen(false);
      setKey("");
      setName("");
      void navigate(`/projects/${project.key}`);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setCreating(false);
    }
  }

  // On a narrow window it covers the page, so it goes once it has been used.
  const sidebar = useSidebar();
  const waiting = countWaiting(useQuestions());
  const closeSheet = () => {
    if (sidebar?.isMobile) sidebar.setOpen(false);
  };

  function submitSearch(e: React.FormEvent) {
    e.preventDefault();
    const q = query.trim();
    if (!q) return;
    const scope = activeKey ? `&project=${activeKey}` : "";
    closeSheet();
    void navigate(`/search?q=${encodeURIComponent(q)}${scope}`);
  }

  function askDelete(project: Project) {
    closeSheet();
    setDeleteError("");
    setToDelete(project);
  }

  async function confirmDelete() {
    if (!toDelete) return;
    setDeleting(true);
    setDeleteError("");
    try {
      await projectsStore.remove(toDelete);
      setToDelete(null);
      if (toDelete.key === activeKey) {
        const next = projects.find((p) => p.id !== toDelete.id);
        void navigate(next ? `/projects/${next.key}` : "/projects", {
          replace: true,
        });
      }
    } catch (err) {
      setDeleteError(errorMessage(err));
    } finally {
      setDeleting(false);
    }
  }

  return (
    <>
      <Sidebar>
        <div className="flex h-14 shrink-0 items-center gap-2.5 px-4">
          <img src="/logo.svg" alt="" className="size-7" />
          <span className="font-semibold text-foreground text-sm">Ticketer</span>
        </div>

        <form onSubmit={submitSearch} className="px-2 pb-2" role="search">
          <InputGroup>
            <InputGroupAddon>
              <Search aria-hidden />
            </InputGroupAddon>
            <InputGroupInput
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              aria-label="Search tickets"
              placeholder="Search tickets…"
            />
          </InputGroup>
        </form>

        <div className="flex items-center justify-between py-1 pr-2 pl-4">
          <h2 className="font-medium text-xs">Projects</h2>
          <IconButton
            label="New project"
            size="icon-sm"
            onClick={() => {
              closeSheet();
              setNewOpen(true);
            }}
          >
            <Plus />
          </IconButton>
        </div>

        <SidebarContent aria-label="Projects" className="px-2 pb-2">
          <SidebarMenu>
            {projects.map((p) => {
              const board = `/projects/${p.key}`;
              const isActive = p.key === activeKey;
              return (
                <SidebarMenuItem key={p.id}>
                  <SidebarMenuButton
                    className={cn("pr-9", isActive && "font-medium text-foreground")}
                    render={<Link to={board} onClick={closeSheet} />}
                  >
                    <span
                      aria-hidden
                      className={cn(
                        "flex size-5 shrink-0 items-center justify-center rounded-md font-semibold text-[.625rem]",
                        isActive
                          ? "bg-primary text-primary-foreground"
                          : "bg-sidebar-accent"
                      )}
                    >
                      {p.key.slice(0, 2)}
                    </span>
                    <span className="truncate">{p.name}</span>
                  </SidebarMenuButton>
                  <IconButton
                    label={`Delete project ${p.name}`}
                    size="icon-xs"
                    className="absolute top-1 right-1 opacity-0 focus-visible:opacity-100 group-hover/menu-item:opacity-100 pointer-coarse:top-2.5 pointer-coarse:opacity-100"
                    onClick={() => askDelete(p)}
                  >
                    <Trash2 />
                  </IconButton>
                  {isActive && (
                    <SidebarMenuSub>
                      <PageLink to={board} icon={LayoutGrid} onClick={closeSheet}>
                        Board
                      </PageLink>
                      <PageLink
                        to={`${board}/backlog`}
                        icon={Inbox}
                        onClick={closeSheet}
                      >
                        Backlog
                      </PageLink>
                      <PageLink
                        to={`${board}/labels`}
                        icon={Tag}
                        onClick={closeSheet}
                      >
                        Labels
                      </PageLink>
                    </SidebarMenuSub>
                  )}
                </SidebarMenuItem>
              );
            })}
          </SidebarMenu>
        </SidebarContent>

        <div className="border-sidebar-border border-t p-2">
          <ConnectionStatus />
          <SidebarMenu>
            <PageLink
              to="/questions"
              icon={MessageCircleQuestion}
              onClick={closeSheet}
              count={waiting}
            >
              Questions
            </PageLink>
            <PageLink to="/settings" icon={SettingsIcon} onClick={closeSheet}>
              Settings
            </PageLink>
          </SidebarMenu>
        </div>
      </Sidebar>

      <FormDialog
        open={newOpen}
        onClose={() => setNewOpen(false)}
        title="New project"
        onSubmit={createProject}
        error={error}
        className="max-w-md"
        footer={
          <>
            <Button variant="outline" onClick={() => setNewOpen(false)}>
              Cancel
            </Button>
            <Button type="submit" loading={creating}>
              Create
            </Button>
          </>
        }
      >
        <Field>
          <FieldLabel>Key</FieldLabel>
          <Input
            value={key}
            placeholder="e.g. WEB"
            onChange={(e) => setKey(e.target.value.toUpperCase())}
          />
          <FieldDescription>
            2-10 letters/numbers. Used as the ticket prefix (WEB-001).
          </FieldDescription>
        </Field>
        <Field>
          <FieldLabel>Name</FieldLabel>
          <Input
            value={name}
            placeholder="e.g. Web App"
            onChange={(e) => setName(e.target.value)}
          />
        </Field>
      </FormDialog>

      <FormDialog
        open={toDelete !== null}
        onClose={() => setToDelete(null)}
        title="Delete project"
        error={deleteError}
        className="max-w-md"
        footer={
          <>
            <Button variant="outline" onClick={() => setToDelete(null)}>
              Cancel
            </Button>
            <Button
              variant="destructive"
              loading={deleting}
              onClick={confirmDelete}
            >
              Delete project
            </Button>
          </>
        }
      >
        <p className="text-muted-foreground text-sm">
          Delete <strong className="text-foreground">{toDelete?.name}</strong> (
          {toDelete?.key})? This permanently removes the project and{" "}
          <strong className="text-foreground">all of its tickets</strong>. This
          cannot be undone.
        </p>
      </FormDialog>
    </>
  );
}

function PageLink({
  to,
  icon: Icon,
  onClick,
  count = 0,
  children,
}: {
  to: string;
  icon: LucideIcon;
  onClick: () => void;
  /** How much waits there for the user. */
  count?: number;
  children: string;
}) {
  const active = useLocation().pathname === to;
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        isActive={active}
        render={
          <Link
            to={to}
            onClick={onClick}
            aria-current={active ? "page" : undefined}
          />
        }
      >
        <Icon aria-hidden />
        <span>{children}</span>
        {count > 0 && (
          <span className="ml-auto rounded-full bg-primary px-1.5 font-medium text-primary-foreground text-xs tabular-nums">
            {count}
            <span className="sr-only"> waiting</span>
          </span>
        )}
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}
