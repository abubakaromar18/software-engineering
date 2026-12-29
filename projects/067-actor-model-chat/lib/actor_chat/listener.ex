defmodule ActorChat.Listener do
  @moduledoc """
  Owns the listening socket and runs a linked acceptor loop.

  Each accepted connection becomes an `ActorChat.Session` under
  `ActorChat.SessionSupervisor`, so sessions outlive a listener crash. The
  listener is a GenServer (rather than a bare Task) so callers can ask for
  the bound port, which matters when it listens on port 0 in tests.
  """
  use GenServer

  require Logger

  alias ActorChat.Session

  # Lines longer than this are delivered in pieces rather than buffered.
  @max_line_bytes 2048

  def start_link(opts), do: GenServer.start_link(__MODULE__, opts, Keyword.take(opts, [:name]))

  @doc "The TCP port the listener is bound to."
  def port(listener \\ __MODULE__), do: GenServer.call(listener, :port)

  def child_spec(opts) do
    %{
      id: Keyword.get(opts, :name, __MODULE__),
      start: {__MODULE__, :start_link, [Keyword.put_new(opts, :name, __MODULE__)]}
    }
  end

  @impl true
  def init(opts) do
    port = Keyword.fetch!(opts, :port)

    socket_opts = [
      :binary,
      packet: :line,
      buffer: @max_line_bytes,
      active: false,
      reuseaddr: true,
      ip: Keyword.get(opts, :ip, {127, 0, 0, 1})
    ]

    case :gen_tcp.listen(port, socket_opts) do
      {:ok, listen} ->
        {:ok, bound} = :inet.port(listen)
        acceptor = spawn_link(fn -> accept_loop(listen) end)
        Logger.info("chat listening on port #{bound}")
        {:ok, %{listen: listen, port: bound, acceptor: acceptor}}

      {:error, reason} ->
        {:stop, {:listen_failed, reason}}
    end
  end

  @impl true
  def handle_call(:port, _from, state), do: {:reply, state.port, state}

  defp accept_loop(listen) do
    {:ok, socket} = :gen_tcp.accept(listen)

    case DynamicSupervisor.start_child(ActorChat.SessionSupervisor, {Session, socket}) do
      {:ok, pid} ->
        :ok = :gen_tcp.controlling_process(socket, pid)
        Session.activate(pid)

      {:error, reason} ->
        Logger.warning("could not start session: #{inspect(reason)}")
        :gen_tcp.close(socket)
    end

    accept_loop(listen)
  end
end
