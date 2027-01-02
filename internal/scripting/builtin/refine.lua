-- Lets a coding agent refine rough tickets: it reads the code, asks you what is
-- unclear, and proposes a spec. It changes nothing. config.lua says which agent.
--
-- It comes with Ticketer, and does nothing until you enable it:
--   ticketer plugin enable refine
-- Then `ticketer ticket refine WEB-001` starts it, or a rule that runs the action
-- refine.start. https://martinsimango.github.io/ticketer/refine describes both,
-- and the settings in config.lua.
ticketer.plugin{
  name = "refine",
  description = "An agent asks what a ticket leaves unclear, and proposes a spec",
  permissions = { "tickets:read", "agents:start" },
}

local config = ticketer.config

-- The user has to name the projects, so that it never starts agents for all of them.
assert(type(config.projects) == "table" and #config.projects > 0,
  'config.lua has to say for which projects, as in return { refine = { agent = "codex", projects = { "WEB" } } }')
-- And the agent: nobody has all of them, so none is assumed.
assert(type(config.agent) == "string",
  'config.lua has to say which agent refines: claude, codex or opencode, as in return { refine = { agent = "codex", projects = { "WEB" } } }')
local projects = {}
for _, key in ipairs(config.projects) do
  projects[string.upper(key)] = true
end

ticketer.action.register("refine.start", function(ticket, how)
  local project = string.match(ticket.id, "^(.+)%-%d+$")
  if not projects[project] then
    return nil, "config.lua doesn't name " .. project .. " among the projects of refine"
  end
  -- It costs money, so once is enough unless somebody says otherwise.
  if ticket.refined and not (how and how.again == true) then
    return nil, ticket.id .. " was refined already. To refine it once more, run refine.start with again = true"
  end
  return ticketer.agent.start{
    ticket = ticket.id,
    refine = true,
    agent = config.agent,
    graphify = config.graphify == true,
    model = config.model,
    effort = config.effort,
  }
end)

-- The user answered, or said what is wrong with the spec. If the last agent on the
-- ticket was ours, it goes on.
ticketer.on("questions.answered", function(event)
  if projects[event.project] then
    local started, err = ticketer.agent.resume(event.entity_id) -- false if it wasn't
    if started == nil then
      error(err)
    end
  end
end)
