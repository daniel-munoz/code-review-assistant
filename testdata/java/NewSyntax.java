import module java.sql;

class NewSyntax extends Base {
    int before() {
        return 1;
    }

    NewSyntax(int x) {
        if (x < 0) {
            throw new IllegalArgumentException();
        }
        super(x);
    }

    void log(String format, Object @Nullable ... args) {
        if (args == null) {
            return;
        }
        System.out.println(format);
    }

    int after(int a) {
        return a > 0 ? a : 0;
    }
}

class Neighbor {
    int untouched() {
        return 1;
    }
}
