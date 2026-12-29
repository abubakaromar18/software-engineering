defmodule ActorChat.Message do
  @moduledoc "A validated chat message."

  @enforce_keys [:id, :room, :from, :text, :at]
  defstruct @enforce_keys

  @type t :: %__MODULE__{
          id: pos_integer(),
          room: String.t(),
          from: String.t(),
          text: String.t(),
          at: DateTime.t()
        }

  @doc """
  Builds a message, trimming the text and rejecting empty or overlong bodies.

      iex> {:ok, m} = ActorChat.Message.new(1, "lobby", "ada", "  hi  ", 500)
      iex> m.text
      "hi"
      iex> ActorChat.Message.new(1, "lobby", "ada", "   ", 500)
      {:error, :empty_message}
  """
  @spec new(pos_integer(), String.t(), String.t(), String.t(), pos_integer()) ::
          {:ok, t()} | {:error, :empty_message | :message_too_long}
  def new(id, room, from, text, max_length) do
    text = String.trim(text)

    cond do
      text == "" ->
        {:error, :empty_message}

      String.length(text) > max_length ->
        {:error, :message_too_long}

      true ->
        {:ok, %__MODULE__{id: id, room: room, from: from, text: text, at: DateTime.utc_now()}}
    end
  end
end
