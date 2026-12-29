defmodule ActorChat.Application do
  @moduledoc """
  Root of the supervision tree.

      ActorChat.Supervisor (rest_for_one)
      ├── ActorChat.Stash             ETS owner: room state that survives room crashes
      ├── ActorChat.RoomRegistry      room name -> pid
      ├── ActorChat.NickRegistry      nick -> session pid (uniqueness)
      ├── ActorChat.RoomSupervisor    DynamicSupervisor, one Room per chat room
      ├── ActorChat.SessionSupervisor DynamicSupervisor, one Session per TCP client
      └── ActorChat.Listener          accepts TCP connections (optional)

  `rest_for_one` encodes the dependencies: everything started after a child
  relies on it, so if the Stash or a Registry dies, the processes that
  depended on it are restarted too and come back consistent.

  Restart intensity matters here. A DynamicSupervisor gives up (and
  crashes itself) after `max_restarts` restarts within `max_seconds`
  *across all of its children*. The OTP default of 3 in 5s would let a few
  unrelated rooms crashing at once take every room down, so the room
  supervisor's budget is configurable and set much higher.
  """
  use Application

  @impl true
  def start(_type, _args) do
    children =
      [
        ActorChat.Stash,
        {Registry, keys: :unique, name: ActorChat.RoomRegistry},
        {Registry, keys: :unique, name: ActorChat.NickRegistry},
        {DynamicSupervisor,
         name: ActorChat.RoomSupervisor,
         strategy: :one_for_one,
         max_restarts: Application.fetch_env!(:actor_chat, :room_max_restarts),
         max_seconds: 5},
        {DynamicSupervisor, name: ActorChat.SessionSupervisor, strategy: :one_for_one}
      ] ++ listener()

    Supervisor.start_link(children, strategy: :rest_for_one, name: ActorChat.Supervisor)
  end

  defp listener do
    if Application.get_env(:actor_chat, :start_listener, false) do
      [{ActorChat.Listener, port: Application.fetch_env!(:actor_chat, :port)}]
    else
      []
    end
  end
end
