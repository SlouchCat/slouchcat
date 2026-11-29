package live

const channelsQuery = "SELECT id FROM live_channels WHERE enabled = 1" // other table: no report

const titleQuery = "SELECT id FROM items WHERE kind = 'movie'" // want `SQL "FROM items" accesses a title table`
