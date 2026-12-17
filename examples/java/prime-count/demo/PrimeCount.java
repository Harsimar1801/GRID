package demo;

public class PrimeCount {
    public static void main(String[] args) {
        int total = 0;
        for (int candidate = 2; candidate <= 100; candidate++) {
            boolean prime = true;
            for (int divisor = 2; divisor * divisor <= candidate; divisor++) {
                if (candidate % divisor == 0) {
                    prime = false;
                    break;
                }
            }
            if (prime) {
                total++;
            }
        }
        System.out.println(total);
    }
}
