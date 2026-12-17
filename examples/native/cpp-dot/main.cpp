#include "dot.hpp"
#include <fstream>
#include <iostream>

int main() {
    const int value = dot({1, 2, 3}, {4, 5, 6});
    std::ofstream artifact("/output/dot.txt");
    std::cout << value << '\n';
    artifact << value << '\n';
    artifact.close();
    return artifact ? 0 : 1;
}
