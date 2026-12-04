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
        // total = total * 2;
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

    // Reparse logs the exception and rethrows it: lost-errors/log-and-rethrow.
    public int Reparse(string s)
    {
        try
        {
            return int.Parse(s);
        }
        catch (FormatException e)
        {
            Console.WriteLine(e);
            throw;
        }
    }

    // Parse's catch only rethrows: defensive/useless-catch.
    public int Parse(string s)
    {
        try
        {
            return int.Parse(s);
        }
        catch (FormatException)
        {
            throw;
        }
    }
}

// Ready alternates && and || four levels deep: readability/mixed-condition.
public static class Shipping
{
    public static bool Ready(bool paid, bool packed, bool held, bool express) =>
        paid && (packed || (express && !held)) || express && held;

    // Label nests a ternary in another's true branch: readability/nested-ternary.
    public static string Label(bool paid, bool held, bool express) =>
        paid ? held ? "held" : express ? "express" : "standard" : "unpaid";

    // Doubled names its result only to return it: readability/immediate-return.
    public static int Doubled(int n)
    {
        var d = n * 2;
        return d;
    }

    // Unit's branches are the same: readability/identical-branches.
    public static string Unit(int n) => n > 1 ? "item" : "item";

    // Positive spells out its condition's value: readability/redundant-boolean.
    public static bool Positive(int n)
    {
        if (n > 0)
        {
            return true;
        }
        return false;
    }
}

// Envelope has no members: incomplete/empty-class.
public class Envelope
{
}
