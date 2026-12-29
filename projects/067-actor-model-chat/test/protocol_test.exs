defmodule ActorChat.ProtocolTest do
  use ExUnit.Case, async: true
  doctest ActorChat.Protocol

  alias ActorChat.{Message, Protocol}

  describe "parse/1" do
    test "recognises every command" do
      assert {:ok, {:nick, "ada_1"}} = Protocol.parse("/nick ada_1\n")
      assert {:ok, {:join, "lobby"}} = Protocol.parse("/join lobby")
      assert {:ok, {:leave, "lobby"}} = Protocol.parse("/leave lobby")
      assert {:ok, {:who, "lobby"}} = Protocol.parse("/who lobby")
      assert {:ok, :rooms} = Protocol.parse("/rooms\r\n")
      assert {:ok, :help} = Protocol.parse("/help")
      assert {:ok, :quit} = Protocol.parse("/quit")
    end

    test "keeps the whole message text, spaces included" do
      assert {:ok, {:msg, "dev", "a  b c"}} = Protocol.parse("/msg dev a  b c\n")
    end

    test "validates nicknames" do
      assert {:error, :invalid_nick} = Protocol.parse("/nick bad-nick!")
      assert {:error, :invalid_nick} = Protocol.parse("/nick " <> String.duplicate("a", 17))
    end

    test "distinguishes bad arguments, unknown commands and blank lines" do
      assert {:error, :bad_arguments} = Protocol.parse("/join")
      assert {:error, :bad_arguments} = Protocol.parse("/msg lobby")
      assert {:error, :unknown_command} = Protocol.parse("hello")
      assert {:error, :empty_line} = Protocol.parse("   \n")
    end
  end

  describe "encoding" do
    test "events and replies are single newline-terminated lines" do
      {:ok, msg} = Message.new(1, "lobby", "ada", "hi all", 100)

      assert IO.iodata_to_binary(Protocol.event("lobby", {:message, msg})) ==
               "MSG lobby ada hi all\n"

      assert IO.iodata_to_binary(Protocol.event("lobby", {:joined, "bob"})) == "JOIN lobby bob\n"
      assert IO.iodata_to_binary(Protocol.event("lobby", {:left, "bob"})) == "LEFT lobby bob\n"
      assert IO.iodata_to_binary(Protocol.history(msg)) == "HIST lobby ada hi all\n"
      assert IO.iodata_to_binary(Protocol.error(:nick_taken)) == "ERR nick_taken\n"
      assert IO.iodata_to_binary(Protocol.rooms(["a", "b"])) == "ROOMS a,b\n"
      assert IO.iodata_to_binary(Protocol.who("a", ["x", "y"])) == "WHO a x,y\n"
    end
  end
end
