defmodule ActorChat.RoomTest do
  use ExUnit.Case, async: true

  import ActorChat.TestHelpers

  alias ActorChat.{Message, Rooms}

  setup do
    {:ok, room: unique_room()}
  end

  test "joining starts the room on demand and returns empty history", %{room: room} do
    assert Rooms.whereis(room) == nil
    assert {:ok, []} = Rooms.join(room, "ada")
    assert is_pid(Rooms.whereis(room))
    assert room in Rooms.list()
    assert Rooms.members(room) == ["ada"]
  end

  test "messages are broadcast to every member, including the sender", %{room: room} do
    other = spawn_member(room, "bob")
    {:ok, _} = Rooms.join(room, "ada")
    assert_receive {:relayed, ^other, {:chat_event, ^room, {:joined, "ada"}}}

    assert {:ok, %Message{from: "ada", text: "hello"}} = Rooms.post(room, "hello")
    assert_receive {:chat_event, ^room, {:message, %Message{text: "hello"}}}
    assert_receive {:relayed, ^other, {:chat_event, ^room, {:message, %Message{text: "hello"}}}}
  end

  test "only members may post, and bad messages are rejected", %{room: room} do
    _ = spawn_member(room, "bob")
    assert {:error, :not_member} = Rooms.post(room, "hi")

    {:ok, _} = Rooms.join(room, "ada")
    assert {:error, :empty_message} = Rooms.post(room, "   ")
    assert {:error, :message_too_long} = Rooms.post(room, String.duplicate("x", 501))
  end

  test "history is bounded and replayed oldest-first to late joiners", %{room: room} do
    {:ok, _} = Rooms.join(room, "ada")
    for i <- 1..7, do: {:ok, _} = Rooms.post(room, "m#{i}")

    # history_limit is 5 in config/test.exs
    assert {:ok, history} = Rooms.join(room, "ada", spawn(fn -> Process.sleep(:infinity) end))
    assert Enum.map(history, & &1.text) == ~w(m3 m4 m5 m6 m7)
    assert Enum.map(history, & &1.id) == [3, 4, 5, 6, 7]
  end

  test "leaving notifies the others; leaving twice is an error", %{room: room} do
    other = spawn_member(room, "bob")
    {:ok, _} = Rooms.join(room, "ada")

    assert :ok = Rooms.leave(room)
    assert_receive {:relayed, ^other, {:chat_event, ^room, {:left, "ada"}}}
    assert {:error, :not_member} = Rooms.leave(room)
    assert Rooms.members(room) == ["bob"]
  end

  test "a member that dies is removed via its monitor", %{room: room} do
    doomed = spawn_member(room, "doomed")
    {:ok, _} = Rooms.join(room, "ada")

    Process.exit(doomed, :kill)
    assert_receive {:chat_event, ^room, {:left, "doomed"}}
    assert Rooms.members(room) == ["ada"]
  end

  test "rejects invalid room names" do
    assert {:error, :invalid_room_name} = Rooms.join("Has Spaces", "ada")
    assert {:error, :invalid_room_name} = Rooms.join(String.duplicate("a", 33), "ada")
  end

  test "calls to a room that does not exist return an error" do
    assert {:error, :no_such_room} = Rooms.post(unique_room("ghost"), "hi")
  end

  test "an empty room stops after its idle timeout and forgets its state" do
    room = unique_room("idle")
    {:ok, pid} = Rooms.ensure_started(room, idle_timeout: 50)
    ref = Process.monitor(pid)

    assert_receive {:DOWN, ^ref, :process, ^pid, :normal}, 1_000
    # :transient + :normal exit means the supervisor does not restart it.
    eventually(fn -> Rooms.whereis(room) == nil end)
    assert ActorChat.Stash.get(room) == nil
  end

  test "a room with members does not idle out" do
    room = unique_room("busy")
    {:ok, pid} = Rooms.ensure_started(room, idle_timeout: 50)
    {:ok, _} = Rooms.join(room, "ada")

    Process.sleep(150)
    assert Process.alive?(pid)
  end
end
