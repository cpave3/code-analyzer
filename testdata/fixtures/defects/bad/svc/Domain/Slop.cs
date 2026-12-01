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
}
