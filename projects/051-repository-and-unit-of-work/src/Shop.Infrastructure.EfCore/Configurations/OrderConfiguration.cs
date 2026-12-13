using Microsoft.EntityFrameworkCore;
using Microsoft.EntityFrameworkCore.Metadata.Builders;
using Microsoft.EntityFrameworkCore.Storage.ValueConversion;
using Shop.Domain;

namespace Shop.Infrastructure.EfCore.Configurations;

internal sealed class OrderConfiguration : IEntityTypeConfiguration<Order>
{
    public void Configure(EntityTypeBuilder<Order> builder)
    {
        builder.ToTable("orders");
        builder.HasKey(order => order.Id);
        builder.Property(order => order.Id).ValueGeneratedNever();
        builder.Property(order => order.CustomerEmail).HasMaxLength(Order.MaxEmailLength).IsRequired();
        builder.HasIndex(order => order.CustomerEmail);
        builder.Property(order => order.Status).HasConversion<string>().HasMaxLength(16);

        // Stored as a sortable integer so "oldest first" can be ordered by the database
        // (SQLite has no native DateTimeOffset type).
        builder.Property(order => order.PlacedAt).HasConversion(new DateTimeOffsetToBinaryConverter());
        builder.Property(order => order.Version).IsConcurrencyToken();
        builder.Ignore(order => order.Total);

        // Lines belong to the order aggregate: owned entities are always loaded and saved with
        // their owner, so a repository can never hand out half an aggregate.
        builder.OwnsMany(order => order.Lines, lines =>
        {
            lines.ToTable("order_lines");
            lines.WithOwner().HasForeignKey("OrderId");
            lines.Property<int>("Id");
            lines.HasKey("Id");
            lines.Property(line => line.Sku).HasMaxLength(Product.MaxSkuLength).IsRequired();
            lines.Property(line => line.UnitPrice).HasPrecision(18, 2);
            lines.Ignore(line => line.LineTotal);
        });
        builder.Navigation(order => order.Lines).UsePropertyAccessMode(PropertyAccessMode.Field);
    }
}
