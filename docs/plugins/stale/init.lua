-- Puts the label "stale" on tickets that have been under review for too long,
-- and takes it away when they move on.
--
-- In config.lua, if 3 days isn't right:
--   return { stale = { days = 5 } }
ticketer.plugin{
  name = "stale",
  description = "Labels tickets that have been under review for too long",
  permissions = { "tickets:read", "tickets:write" },
}

local dates = require("dates")
local days = ticketer.config.days or 3

-- The labels without "stale", and whether it was there.
local function without_stale(labels)
  local others, found = {}, false
  for _, label in ipairs(labels) do
    if label == "stale" then
      found = true
    else
      table.insert(others, label)
    end
  end
  return others, found
end

ticketer.timer.every(60 * 60, function()
  local before = dates.days_ago(days)
  for _, ticket in ipairs(assert(ticketer.ticket.list{ status = "under_review" })) do
    local labels, stale = without_stale(ticket.labels)
    if not stale and ticket.updated_at < before then
      table.insert(labels, "stale")
      assert(ticketer.ticket.update(ticket.id, { labels = labels }))
    end
  end
end)

ticketer.on("ticket.moved", function(event)
  if event.data.to == "under_review" then
    return
  end
  -- The event has the ticket as it was then. Read it as it is now.
  local ticket = ticketer.ticket.get(event.entity_id)
  if not ticket then
    return -- deleted since
  end
  local labels, stale = without_stale(ticket.labels)
  if stale then
    assert(ticketer.ticket.update(ticket.id, { labels = labels }))
  end
end)
