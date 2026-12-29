defmodule ActorChat.MessageTest do
  use ExUnit.Case, async: true
  doctest ActorChat.Message

  alias ActorChat.Message

  test "rejects text longer than the limit, counting characters not bytes" do
    assert {:ok, _} = Message.new(1, "r", "ada", String.duplicate("é", 5), 5)
    assert {:error, :message_too_long} = Message.new(1, "r", "ada", String.duplicate("é", 6), 5)
  end

  test "stamps the message with its id, room and author" do
    assert {:ok, %Message{id: 7, room: "r", from: "ada", at: %DateTime{}}} =
             Message.new(7, "r", "ada", "hi", 10)
  end
end
