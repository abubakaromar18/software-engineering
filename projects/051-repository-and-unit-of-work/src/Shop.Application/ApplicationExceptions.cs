namespace Shop.Application;

/// <summary>The request itself is invalid (bad input, unknown references). Not retryable.</summary>
public sealed class InvalidCommandException : Exception
{
    public InvalidCommandException(string message)
        : base(message)
    {
    }

    public InvalidCommandException(string message, Exception innerException)
        : base(message, innerException)
    {
    }

    public InvalidCommandException()
        : base("The command is invalid.")
    {
    }
}

/// <summary>The aggregate a command refers to does not exist.</summary>
public sealed class NotFoundException : Exception
{
    public NotFoundException(string message)
        : base(message)
    {
    }

    public NotFoundException(string message, Exception innerException)
        : base(message, innerException)
    {
    }

    public NotFoundException()
        : base("Not found.")
    {
    }
}
