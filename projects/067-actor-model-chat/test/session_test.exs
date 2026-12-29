defmodule ActorChat.SessionTest do
  @moduledoc """
  End-to-end tests over real TCP sockets on localhost.
  """
  use ExUnit.Case, async: false

  import ActorChat.TestHelpers

  alias ActorChat.Rooms

  setup do
    name = :"listener_#{System.unique_integer([:positive])}"
    start_supervised!({ActorChat.Listener, port: 0, name: name})
    {:ok, port: ActorChat.Listener.port(name)}
  end

  defp connect(port) do
    {:ok, sock} = :gen_tcp.connect({127, 0, 0, 1}, port, [:binary, packet: :line, active: false])
    assert "OK welcome" <> _ = recv(sock)
    sock
  end

  defp send_line(sock, line), do: :ok = :gen_tcp.send(sock, line <> "\n")

  defp recv(sock) do
    {:ok, line} = :gen_tcp.recv(sock, 0, 1_000)
    String.trim_trailing(line)
  end

  defp login(port, nick) do
    sock = connect(port)
    send_line(sock, "/nick " <> nick)
    assert recv(sock) == "OK nick " <> nick
    sock
  end

  test "two clients chat in a room", %{port: port} do
    room = unique_room()
    ada = login(port, "ada#{rem(System.unique_integer([:positive]), 1000)}")
    # The call's reply is written before the JOIN broadcast queued in the
    # session's mailbox, so the acknowledgement always comes first.
    send_line(ada, "/join " <> room)
    assert recv(ada) == "OK joined " <> room
    assert recv(ada) =~ ~r/^JOIN #{room} ada/

    bob = login(port, "bob#{rem(System.unique_integer([:positive]), 1000)}")
    send_line(bob, "/join " <> room)
    assert recv(bob) == "OK joined " <> room
    assert recv(bob) =~ ~r/^JOIN #{room} bob/
    assert recv(ada) =~ ~r/^JOIN #{room} bob/

    send_line(bob, "/msg #{room} hi ada")
    assert recv(ada) =~ ~r/^MSG #{room} bob\d* hi ada$/
    assert recv(bob) =~ ~r/^MSG #{room} bob\d* hi ada$/
  end

  test "late joiners receive history; /who and /rooms report state", %{port: port} do
    room = unique_room()
    ada = login(port, "hist_a")
    send_line(ada, "/join " <> room)
    _join = recv(ada)
    _ok = recv(ada)
    send_line(ada, "/msg #{room} first")
    assert recv(ada) == "MSG #{room} hist_a first"

    bob = login(port, "hist_b")
    send_line(bob, "/join " <> room)
    assert recv(bob) == "HIST #{room} hist_a first"
    assert recv(bob) == "OK joined " <> room
    assert recv(bob) == "JOIN #{room} hist_b"

    send_line(bob, "/who " <> room)
    assert recv(bob) == "WHO #{room} hist_a,hist_b"
    send_line(bob, "/rooms")
    assert "ROOMS " <> names = recv(bob)
    assert room in String.split(names, ",")
  end

  test "nicknames are unique and freed on disconnect", %{port: port} do
    first = login(port, "unique_n")
    second = connect(port)
    send_line(second, "/nick unique_n")
    assert recv(second) == "ERR nick_taken"

    :gen_tcp.close(first)
    eventually(fn -> Registry.lookup(ActorChat.NickRegistry, "unique_n") == [] end)
    send_line(second, "/nick unique_n")
    assert recv(second) == "OK nick unique_n"
  end

  test "errors are reported without dropping the connection", %{port: port} do
    sock = connect(port)
    send_line(sock, "/join lobby")
    assert recv(sock) == "ERR set_nick_first"
    send_line(sock, "/bogus")
    assert recv(sock) == "ERR unknown_command"
    send_line(sock, "/nick err_user")
    assert recv(sock) == "OK nick err_user"
    send_line(sock, "/join Not Valid")
    assert recv(sock) == "ERR bad_arguments"
    send_line(sock, "/msg " <> unique_room() <> " hello")
    assert recv(sock) == "ERR no_such_room"
    send_line(sock, "/help")
    assert "OK commands:" <> _ = recv(sock)
  end

  test "a disconnecting client leaves its rooms", %{port: port} do
    room = unique_room()
    {:ok, _} = Rooms.join(room, "watcher")
    sock = login(port, "leaver")
    send_line(sock, "/join " <> room)
    assert recv(sock) == "OK joined " <> room
    assert recv(sock) == "JOIN #{room} leaver"

    send_line(sock, "/quit")
    assert recv(sock) == "OK bye"
    assert_receive {:chat_event, ^room, {:left, "leaver"}}, 1_000
  end

  test "a client survives its room crashing", %{port: port} do
    room = unique_room()
    sock = login(port, "survivor")
    send_line(sock, "/join " <> room)
    _join = recv(sock)
    _ok = recv(sock)

    Process.exit(Rooms.whereis(room), :kill)

    send_line(sock, "/msg #{room} still talking")
    assert recv(sock) == "MSG #{room} survivor still talking"
  end
end
