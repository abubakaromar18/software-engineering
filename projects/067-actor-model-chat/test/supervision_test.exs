defmodule ActorChat.SupervisionTest do
  @moduledoc """
  Crash recovery: kill processes and check the system heals.
  """
  use ExUnit.Case, async: true

  import ActorChat.TestHelpers

  alias ActorChat.{Message, Rooms}

  test "a killed room is restarted with its history and members intact" do
    room = unique_room("crashy")
    bob = spawn_member(room, "bob")
    {:ok, _} = Rooms.join(room, "ada")
    {:ok, _} = Rooms.post(room, "before the crash")

    old = Rooms.whereis(room)
    Process.exit(old, :kill)

    new = eventually(fn -> (pid = Rooms.whereis(room)) && pid != old && pid end)
    assert is_pid(new)

    assert Enum.map(Rooms.history(room), & &1.text) == ["before the crash"]
    assert Rooms.members(room) == ["ada", "bob"]

    # Members never re-joined, yet still receive messages from the new room.
    {:ok, %Message{id: 2}} = Rooms.post(room, "after the crash")
    assert_receive {:chat_event, ^room, {:message, %Message{text: "after the crash"}}}

    assert_receive {:relayed, ^bob,
                    {:chat_event, ^room, {:message, %Message{text: "after the crash"}}}}
  end

  test "the restarted room re-monitors members, even ones that died during the outage" do
    room = unique_room("outage")
    doomed = spawn_member(room, "doomed")
    {:ok, _} = Rooms.join(room, "ada")

    old = Rooms.whereis(room)
    # Suspend the supervisor so the member dies while no room process exists.
    :sys.suspend(ActorChat.RoomSupervisor)
    Process.exit(old, :kill)
    Process.exit(doomed, :kill)
    :sys.resume(ActorChat.RoomSupervisor)

    assert_receive {:chat_event, ^room, {:left, "doomed"}}, 1_000
    assert Rooms.members(room) == ["ada"]
  end

  test "a crash in one room does not affect another" do
    [a, b] = [unique_room("a"), unique_room("b")]
    {:ok, _} = Rooms.join(a, "ada")
    {:ok, _} = Rooms.join(b, "ada")
    b_pid = Rooms.whereis(b)

    Process.exit(Rooms.whereis(a), :kill)

    assert Rooms.whereis(b) == b_pid
    assert {:ok, _} = Rooms.post(b, "still here")
  end

  test "callers racing a restart are retried transparently" do
    room = unique_room("race")
    {:ok, _} = Rooms.join(room, "ada")

    Process.exit(Rooms.whereis(room), :kill)
    # Called immediately: the name may be unregistered for a moment.
    assert {:ok, _} = Rooms.post(room, "no gap visible")
  end

  test "the room supervisor tolerates a burst of crashes across rooms" do
    rooms = for _ <- 1..10, do: unique_room("burst")
    for r <- rooms, do: {:ok, _} = Rooms.join(r, "ada")
    sup = Process.whereis(ActorChat.RoomSupervisor)

    for r <- rooms, do: Process.exit(Rooms.whereis(r), :kill)

    for r <- rooms, do: assert({:ok, _} = Rooms.post(r, "recovered"))
    assert Process.whereis(ActorChat.RoomSupervisor) == sup
  end
end
