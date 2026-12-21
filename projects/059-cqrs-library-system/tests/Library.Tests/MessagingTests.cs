using Library.Messaging;
using Library.WriteModel;
using Xunit;

namespace Library.Tests;

public class CommandBusTests
{
    private sealed record Ping(string Text) : ICommand;

    private sealed class PingHandler(List<string> log) : ICommandHandler<Ping>
    {
        public int Calls { get; private set; }

        public Task<CommandResult> HandleAsync(Ping command, CancellationToken cancellationToken)
        {
            Calls++;
            log.Add("handler");
            return Task.FromResult(new CommandResult(42));
        }
    }

    private sealed class Recording(string name, List<string> log) : ICommandMiddleware
    {
        public async Task<CommandResult> InvokeAsync(ICommand command, CommandStep continuation, CancellationToken cancellationToken)
        {
            log.Add($"{name}>");
            var result = await continuation();
            log.Add($"<{name}");
            return result;
        }
    }

    private sealed class FailingThen(int failures) : ICommandMiddleware
    {
        public int Attempts { get; private set; }

        public Task<CommandResult> InvokeAsync(ICommand command, CommandStep continuation, CancellationToken cancellationToken) =>
            ++Attempts <= failures ? throw new ConcurrencyException("s", 1, 2) : continuation();
    }

    private sealed class PingValidator : ICommandValidator<Ping>
    {
        public IEnumerable<ValidationError> Validate(Ping command)
        {
            if (string.IsNullOrEmpty(command.Text))
            {
                yield return new("Text", "required");
                yield return new("Text", "really required");
            }
        }
    }

    [Fact]
    public async Task Middleware_wraps_the_handler_in_registration_order()
    {
        var log = new List<string>();
        var bus = new CommandBus().Use(new Recording("outer", log)).Use(new Recording("inner", log)).Register(new PingHandler(log));

        var result = await bus.SendAsync(new Ping("hi"));

        Assert.Equal(42, result.Position);
        Assert.Equal(["outer>", "inner>", "handler", "<inner", "<outer"], log);
    }

    [Fact]
    public async Task Unknown_commands_and_duplicate_handlers_are_errors()
    {
        var bus = new CommandBus();
        await Assert.ThrowsAsync<InvalidOperationException>(() => bus.SendAsync(new Ping("x")));

        bus.Register(new PingHandler([]));
        Assert.Throws<InvalidOperationException>(() => bus.Register(new PingHandler([])));
    }

    [Fact]
    public async Task Validation_reports_every_error_and_skips_the_handler()
    {
        var handler = new PingHandler([]);
        var bus = new CommandBus().Use(new ValidationMiddleware().Register(new PingValidator())).Register(handler);

        var ex = await Assert.ThrowsAsync<ValidationException>(() => bus.SendAsync(new Ping("")));

        Assert.Equal(2, ex.Errors.Count);
        Assert.Equal(0, handler.Calls);
    }

    [Fact]
    public async Task Conflicts_are_retried_until_the_attempt_limit()
    {
        var flaky = new FailingThen(failures: 2);
        var bus = new CommandBus().Use(new RetryOnConflictMiddleware(maxAttempts: 3)).Use(flaky).Register(new PingHandler([]));
        Assert.Equal(42, (await bus.SendAsync(new Ping("x"))).Position);
        Assert.Equal(3, flaky.Attempts);

        var hopeless = new FailingThen(failures: 10);
        var strict = new CommandBus().Use(new RetryOnConflictMiddleware(maxAttempts: 3)).Use(hopeless).Register(new PingHandler([]));
        await Assert.ThrowsAsync<ConcurrencyException>(() => strict.SendAsync(new Ping("x")));
        Assert.Equal(3, hopeless.Attempts);
    }
}

public class QueryBusTests
{
    private sealed record Echo(int Value) : IQuery<string>;

    private sealed class EchoHandler : IQueryHandler<Echo, string>
    {
        public Task<string> HandleAsync(Echo query, CancellationToken cancellationToken) => Task.FromResult($"echo {query.Value}");
    }

    [Fact]
    public async Task Routes_to_the_typed_handler()
    {
        var bus = new QueryBus().Register(new EchoHandler());

        Assert.Equal("echo 7", await bus.SendAsync(new Echo(7)));
        await Assert.ThrowsAsync<InvalidOperationException>(() => new QueryBus().SendAsync(new Echo(1)));
    }
}
