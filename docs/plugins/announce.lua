-- Posts a message, for example to Slack, when a ticket is done.
--
-- In config.lua:
--   return { announce = { url = "https://hooks.example.com/services/..." } }
-- Its host must also be in the permissions below.
ticketer.plugin{
  name = "announce",
  description = "Posts a message, for example to Slack, when a ticket is done",
  permissions = { "tickets:read", "network:hooks.example.com" },
}

local url = assert(ticketer.config.url, "config.lua has no url for announce")

ticketer.on("ticket.moved", function(event)
  local ticket, from, to = event.data.ticket, event.data.from, event.data.to
  if to ~= "done" or from == to then
    return
  end
  local text = string.format("%s is done: %s", ticket.id, ticket.title)
  -- An error makes Ticketer call this function again later.
  assert(ticketer.webhook.post(url, { text = text }))
end)
