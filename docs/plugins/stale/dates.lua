local dates = {}

-- The time some days ago, as tickets have it. Such texts sort by time.
function dates.days_ago(days)
  return os.date("!%Y-%m-%dT%H:%M:%S", os.time() - days * 24 * 60 * 60)
end

return dates
