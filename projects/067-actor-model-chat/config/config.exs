import Config

config :actor_chat,
  # TCP port for the line-protocol server.
  port: 4040,
  # Start the TCP listener with the application.
  start_listener: true,
  # Messages each room keeps for late joiners and crash recovery.
  history_limit: 50,
  # An empty room shuts itself down after this many milliseconds.
  idle_timeout: :timer.minutes(5),
  # Longest accepted message body, in characters.
  max_message_length: 500,
  # Room restarts tolerated per 5 seconds, summed over all rooms, before the
  # room supervisor itself gives up.
  room_max_restarts: 50

import_config "#{config_env()}.exs"
