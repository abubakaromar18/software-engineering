import Config

# Tests start their own listener on an ephemeral port.
config :actor_chat, start_listener: false, history_limit: 5
