package demo;

final class Vector {
    private Vector() {}

    static int dot(int[] left, int[] right) {
        if (left.length != right.length) {
            throw new IllegalArgumentException("vector lengths differ");
        }
        int sum = 0;
        for (int index = 0; index < left.length; index++) {
            sum += left[index] * right[index];
        }
        return sum;
    }
}
