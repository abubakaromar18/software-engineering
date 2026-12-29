defmodule ActorChat.Protocol do
  @moduledoc """
  The line-based text protocol spoken over TCP. Pure functions only, so the
  wire format is tested without sockets.

  Client -> server (one command per line):

      /nick NAME          set your nickname (required before joining)
      /join ROOM          join a room; replies with its recent history
      /leave ROOM         leave a room
      /msg ROOM TEXT      post TEXT to ROOM
      /rooms              list running rooms
      /who ROOM           list a room's members
      /help               list commands
      /quit               disconnect

  Server -> client:

      OK <detail>
      ERR <reason>
      MSG <room> <nick> <text>      a live message
      HIST <room> <nick> <text>     a past message, sent on join
      JOIN <room> <nick>
      LEFT <room> <nick>
      ROOMS <room,room,...>
      WHO <room> <nick,nick,...>
  """

  alias ActorChat.Message

  @nick ~r/\A[A-Za-z0-9_]{1,16}\z/

  @type command ::
          {:nick, String.t()}
          | {:join, String.t()}
          | {:leave, String.t()}
          | {:msg, String.t(), String.t()}
          | {:who, String.t()}
          | :rooms
          | :help
          | :quit

  @doc """
  Parses one line from a client.

      iex> ActorChat.Protocol.parse("/msg lobby hello there\\r\\n")
      {:ok, {:msg, "lobby", "hello there"}}
      iex> ActorChat.Protocol.parse("/dance")
      {:error, :unknown_command}
  """
  @spec parse(String.t()) :: {:ok, command()} | {:error, atom()}
  def parse(line) do
    line
    |> String.trim_trailing()
    |> String.split(" ", parts: 3, trim: true)
    |> to_command()
  end

  defp to_command(["/nick", nick]) do
    if Regex.match?(@nick, nick), do: {:ok, {:nick, nick}}, else: {:error, :invalid_nick}
  end

  defp to_command(["/join", room]), do: {:ok, {:join, room}}
  defp to_command(["/leave", room]), do: {:ok, {:leave, room}}
  defp to_command(["/who", room]), do: {:ok, {:who, room}}
  defp to_command(["/msg", room, text]), do: {:ok, {:msg, room, text}}
  defp to_command(["/rooms"]), do: {:ok, :rooms}
  defp to_command(["/help"]), do: {:ok, :help}
  defp to_command(["/quit"]), do: {:ok, :quit}
  defp to_command([]), do: {:error, :empty_line}

  defp to_command([cmd | _])
       when cmd in ~w(/nick /join /leave /who /msg /rooms /help /quit),
       do: {:error, :bad_arguments}

  defp to_command(_), do: {:error, :unknown_command}

  @doc "Text for the `/help` reply."
  def help, do: "commands: /nick /join /leave /msg /rooms /who /help /quit"

  @doc "Encodes a room event pushed by `ActorChat.Room` as one line."
  @spec event(String.t(), ActorChat.Room.event()) :: iodata()
  def event(room, {:message, %Message{from: from, text: text}}),
    do: line(["MSG", room, from, text])

  def event(room, {:joined, nick}), do: line(["JOIN", room, nick])
  def event(room, {:left, nick}), do: line(["LEFT", room, nick])

  @doc "Encodes a past message replayed on join."
  @spec history(Message.t()) :: iodata()
  def history(%Message{room: room, from: from, text: text}), do: line(["HIST", room, from, text])

  def ok(detail), do: line(["OK", detail])
  def error(reason), do: line(["ERR", to_string(reason)])
  def rooms(names), do: line(["ROOMS", Enum.join(names, ",")])
  def who(room, nicks), do: line(["WHO", room, Enum.join(nicks, ",")])

  defp line(parts), do: [Enum.join(parts, " "), "\n"]
end
