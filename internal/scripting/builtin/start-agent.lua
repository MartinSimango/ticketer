-- Starts a coding agent when you move a ticket to In Progress. config.lua says
-- which agent.
--
-- It comes with Ticketer, and does nothing until you enable it:
--   ticketer plugin enable start-agent
-- Its settings are in config.lua. https://martinsimango.github.io/ticketer/start-agent
-- describes them. To change what it does, copy it to plugins/start-agent.lua.
ticketer.plugin{
  name = "start-agent",
  description = "Starts an agent on a ticket that you move to In Progress",
  permissions = { "tickets:read", "agents:start" },
}

local config = ticketer.config
local column = config.column or "in_progress"

-- The user has to name the projects, so that it never starts agents for all of them.
assert(type(config.projects) == "table" and #config.projects > 0,
  'config.lua has to say for which projects, as in return { ["start-agent"] = { agent = "codex", projects = { "WEB" } } }')
local projects = {}
for _, key in ipairs(config.projects) do
  projects[string.upper(key)] = true
end
for _, effort in ipairs{ "none", "low", "medium", "high" } do
  assert(config[effort] == nil or type(config[effort]) == "table",
    "in config.lua, " .. effort .. ' has to be a table, as in ' .. effort .. ' = { model = "sonnet" }')
  -- Nobody has all agents, so none is assumed.
  assert(type((config[effort] or {}).agent or config.agent) == "string",
    "config.lua has to say which agent start-agent starts for tickets with the effort " .. effort
      .. ': claude, codex, opencode, gemini, copilot or cursor, as in return { ["start-agent"] = { agent = "codex", projects = { "WEB" } } }')
end
assert(config.permission_mode == nil or config.agent ~= nil,
  "in config.lua, start-agent has a permission_mode for all tickets but no agent for all. Put it next to the agent it is for")

ticketer.on("ticket.moved", function(event)
  local move = event.data
  if move.to ~= column or move.from == move.to or not projects[event.project] then
    return
  end
  -- Only what a person does: an agent over MCP, a plugin or a rule has another origin.
  if event.origin ~= "api" then
    return
  end
  -- If Ticketer or this plugin was off for a while, old events come now.
  if event.timestamp < os.date("!%Y-%m-%dT%H:%M:%S", os.time() - 600) then
    ticketer.log.warn("didn't start an agent on " .. event.entity_id .. ": it was moved more than 10 minutes ago")
    return
  end

  local how = config[move.ticket.effort] or {}
  local agent = how.agent or config.agent
  -- The permission_mode for all efforts is that of the agent for all of them.
  local mode = how.permission_mode
  if mode == nil and (how.agent == nil or how.agent == config.agent) then
    mode = config.permission_mode
  end
  assert(ticketer.agent.start{
    ticket = move.ticket.id,
    agent = agent,
    model = how.model,
    effort = how.effort,
    permission_mode = mode,
    worktree = config.worktree ~= false,
  })
end)

-- The user answered what an agent asked. If it was one of ours, it goes on.
ticketer.on("questions.answered", function(event)
  if not projects[event.project] then
    return
  end
  local ticket = ticketer.ticket.get(event.entity_id)
  if ticket and ticket.status == column then
    local started, err = ticketer.agent.resume(ticket.id) -- false if we started none
    if started == nil then
      error(err)
    end
  end
end)
