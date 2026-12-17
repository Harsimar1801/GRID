package demo;

import java.nio.file.Files;
import java.nio.file.Path;

public class Main {
    public static void main(String[] args) throws Exception {
        int value = Vector.dot(new int[]{1, 2, 3}, new int[]{4, 5, 6});
        System.out.println(value);
        Files.writeString(Path.of("/output/result.txt"), value + "\n");
    }
}
