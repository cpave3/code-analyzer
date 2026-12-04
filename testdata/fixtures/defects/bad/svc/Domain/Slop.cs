using System;

namespace Shop.Domain;

public class Slop
{
    public int Run()
    {
        // for now, count from zero
        var total = 0;
        // increment the total
        total++;
        return total;
    }

    public void Flush() { throw new System.NotImplementedException(); }

    public int Load()
    {
        var n = 0;
        try
        {
            n = int.Parse("1");
        }
        catch (Exception e)
        {
            Console.WriteLine(e);
        }
        return n;
    }
}

// Ready alternates && and || four levels deep: readability/mixed-condition.
public static class Shipping
{
    public static bool Ready(bool paid, bool packed, bool held, bool express) =>
        paid && (packed || (express && !held)) || express && held;
}
